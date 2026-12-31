// @effect-diagnostics nodeBuiltinImport:off - verifies the signature with a throwaway key.
import * as NodeCrypto from "node:crypto";

import { assert, it } from "@effect/vitest";
import { EnvironmentId, ThreadId } from "@t3tools/contracts";
import * as Effect from "effect/Effect";
import * as Fiber from "effect/Fiber";
import * as Layer from "effect/Layer";
import * as Schema from "effect/Schema";
import * as TestClock from "effect/testing/TestClock";
import * as HttpClient from "effect/http/HttpClient";
import * as HttpClientError from "effect/http/HttpClientError";
import type * as HttpClientRequest from "effect/http/HttpClientRequest";
import * as HttpClientResponse from "effect/http/HttpClientResponse";

import * as FcmClient from "./FcmClient.ts";

const keyPair = () =>
  NodeCrypto.generateKeyPairSync("rsa", {
    modulusLength: 2048,
    publicKeyEncoding: { type: "spki", format: "pem" },
    privateKeyEncoding: { type: "pkcs8", format: "pem" },
  });
const { publicKey, privateKey } = keyPair();
const account = {
  projectId: "test-project",
  clientEmail: "sender@test-project.iam.gserviceaccount.com",
  privateKey,
};
const input = {
  account,
  token: "device-token",
  ttlSeconds: 3600,
  data: {
    kind: "finished" as const,
    environmentId: EnvironmentId.make("environment:one"),
    threadId: ThreadId.make("thread:one"),
    alertId: "run:one",
    sentAt: "0",
  },
};
const decodeJson = Schema.decodeUnknownSync(Schema.fromJsonString(Schema.Unknown));
const bodyText = (request: HttpClientRequest.HttpClientRequest) => {
  if (request.body._tag !== "Uint8Array") throw new Error("Expected an encoded body");
  return new TextDecoder().decode(request.body.body);
};
const fcmFailure = (status: number, errorCode: string) =>
  Response.json(
    {
      error: {
        status: "PERMISSION_DENIED",
        details: [{ "@type": "type.googleapis.com/google.firebase.fcm.v1.FcmError", errorCode }],
      },
    },
    { status },
  );
const granted = (token: string) => Response.json({ access_token: token });

/** A `null` response stands for a transport failure. */
function layerTest(
  requests: Array<HttpClientRequest.HttpClientRequest>,
  responses: Array<Response | null>,
) {
  const http = HttpClient.make((request) => {
    requests.push(request);
    const response = responses.shift();
    if (response === undefined) return Effect.die("unexpected request");
    return response === null
      ? Effect.fail(
          new HttpClientError.HttpClientError({
            reason: new HttpClientError.TransportError({ request }),
          }),
        )
      : Effect.succeed(HttpClientResponse.fromWeb(request, response));
  });
  return FcmClient.layer.pipe(Layer.provide(Layer.succeed(HttpClient.HttpClient, http)));
}

it.effect("authorizes once for messaging and sends a data-only high priority message", () => {
  const requests: Array<HttpClientRequest.HttpClientRequest> = [];
  return Effect.gen(function* () {
    const client = yield* FcmClient.FcmClient;
    yield* client.send(input);
    yield* client.send(input);
    assert.deepStrictEqual(
      requests.map((request) => request.url),
      [
        "https://oauth2.googleapis.com/token",
        "https://fcm.googleapis.com/v1/projects/test-project/messages:send",
        "https://fcm.googleapis.com/v1/projects/test-project/messages:send",
      ],
    );
    const assertion = new URLSearchParams(bodyText(requests[0]!)).get("assertion")!;
    const [header, claims, signature] = assertion.split(".");
    assert.isTrue(
      NodeCrypto.verify(
        "RSA-SHA256",
        Buffer.from(`${header}.${claims}`),
        publicKey,
        Buffer.from(signature!, "base64url"),
      ),
    );
    assert.deepStrictEqual(decodeJson(Buffer.from(claims!, "base64url").toString()), {
      iss: account.clientEmail,
      scope: "https://www.googleapis.com/auth/firebase.messaging",
      aud: "https://oauth2.googleapis.com/token",
      iat: 0,
      exp: 3600,
    });
    assert.strictEqual(requests[1]!.headers.authorization, "Bearer first");
    assert.deepStrictEqual(decodeJson(bodyText(requests[1]!)), {
      message: {
        token: "device-token",
        data: input.data,
        android: { priority: "HIGH", ttl: "3600s" },
      },
    });
    // A replaced key is used at once rather than after the old access token ages out.
    yield* client.send({ ...input, account: { ...account, privateKey: keyPair().privateKey } });
    assert.strictEqual(requests[4]!.headers.authorization, "Bearer second");
  }).pipe(
    Effect.provide(
      layerTest(requests, [
        granted("first"),
        Response.json({}),
        Response.json({}),
        granted("second"),
        Response.json({}),
      ]),
    ),
  );
});

it.effect("names why a send failed, without any secret, and signs in again after a 401", () => {
  const requests: Array<HttpClientRequest.HttpClientRequest> = [];
  return Effect.gen(function* () {
    const client = yield* FcmClient.FcmClient;
    const failures = [];
    for (let attempt = 0; attempt < 5; attempt++) {
      failures.push(yield* client.send(input).pipe(Effect.flip));
    }
    assert.deepStrictEqual(
      failures.map((error) => [error.reason, error.status, error.code]),
      [
        ["denied", 401, null],
        ["token_gone", 404, "UNREGISTERED"],
        ["wrong_project", 403, "SENDER_ID_MISMATCH"],
        ["denied", 403, "PERMISSION_DENIED"],
        ["rejected", 400, null],
      ],
    );
    assert.strictEqual(requests[3]!.headers.authorization, "Bearer fresh");
    for (const secret of ["device-token", "stale", "fresh", "PRIVATE KEY", "do not repeat"]) {
      assert.notInclude(
        failures.map((error) => `${error.message}${JSON.stringify(error)}`).join(),
        secret,
      );
    }
  }).pipe(
    Effect.provide(
      layerTest(requests, [
        granted("stale"),
        Response.json({}, { status: 401 }),
        granted("fresh"),
        fcmFailure(404, "UNREGISTERED"),
        fcmFailure(403, "SENDER_ID_MISMATCH"),
        Response.json({ error: { status: "PERMISSION_DENIED" } }, { status: 403 }),
        Response.json({ error: { status: "do not repeat: device-token" } }, { status: 400 }),
      ]),
    ),
  );
});

it.effect("retries throttling, server and transport failures a bounded number of times", () => {
  const requests: Array<HttpClientRequest.HttpClientRequest> = [];
  return Effect.gen(function* () {
    const client = yield* FcmClient.FcmClient;
    const recovered = yield* Effect.forkChild(client.send(input));
    yield* TestClock.adjust("10 seconds");
    yield* Fiber.join(recovered);
    assert.strictEqual(requests.length, 4);
    const given = yield* Effect.forkChild(client.send(input).pipe(Effect.flip));
    yield* TestClock.adjust("10 seconds");
    assert.strictEqual((yield* Fiber.join(given)).reason, "unreachable");
    assert.strictEqual(requests.length, 7);
  }).pipe(
    Effect.provide(
      layerTest(requests, [
        null,
        granted("token"),
        Response.json({}, { status: 429 }),
        Response.json({}),
        null,
        Response.json({}, { status: 503 }),
        null,
      ]),
    ),
  );
});

it.effect("reports a key Google refuses", () => {
  return Effect.gen(function* () {
    const client = yield* FcmClient.FcmClient;
    const error = yield* client.send(input).pipe(Effect.flip);
    assert.deepStrictEqual(
      [error.stage, error.reason, error.code],
      ["authorize", "invalid_key", "invalid_grant"],
    );
  }).pipe(
    Effect.provide(layerTest([], [Response.json({ error: "invalid_grant" }, { status: 400 })])),
  );
});
