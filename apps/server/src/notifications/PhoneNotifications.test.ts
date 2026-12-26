// @effect-diagnostics nodeBuiltinImport:off - generates a throwaway key and opens sealed text.
import * as NodeCrypto from "node:crypto";

import * as NodeCryptoLayer from "@effect/platform-node/NodeCrypto";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { assert, it } from "@effect/vitest";
import {
  AuthSessionId,
  EnvironmentId,
  PhoneNotificationSealed,
  RuntimeRequestId,
  ThreadId,
} from "@t3tools/contracts";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Schema from "effect/Schema";
import * as Stream from "effect/Stream";

import * as ServerSecretStore from "../auth/ServerSecretStore.ts";
import * as SessionStore from "../auth/SessionStore.ts";
import * as ServerConfig from "../config.ts";
import * as ServerEnvironment from "../environment/ServerEnvironment.ts";
import * as FcmClient from "./FcmClient.ts";
import * as PhoneNotifications from "./PhoneNotifications.ts";
import { parseServiceAccount, SERVICE_ACCOUNT_SECRET } from "./serviceAccount.ts";

const { privateKey } = NodeCrypto.generateKeyPairSync("rsa", {
  modulusLength: 2048,
  publicKeyEncoding: { type: "spki", format: "pem" },
  privateKeyEncoding: { type: "pkcs8", format: "pem" },
});
const keyFile = {
  type: "service_account",
  project_id: "test-project",
  client_email: "sender@test-project.iam.gserviceaccount.com",
  private_key: privateKey,
};

type Sent = Parameters<FcmClient.FcmClient["Service"]["send"]>[0];
const first = AuthSessionId.make("session-first");
const second = AuthSessionId.make("session-second");
const all = { needsYou: true, finished: true, failed: true };
const alert = {
  kind: "finished" as const,
  threadId: ThreadId.make("thread:one"),
  alertId: "run:1",
};

function layerTest(input: {
  readonly sent: Array<Sent>;
  /** Sessions still signed in, and when each expires relative to now in hours. */
  readonly sessions: Map<AuthSessionId, number>;
  /** Sessions that may only read; the rest may also operate. */
  readonly readOnly?: ReadonlySet<AuthSessionId>;
  readonly failing?: Map<string, FcmClient.FcmError["reason"]>;
  /** Runs once the active sessions are read. */
  readonly afterList?: () => Effect.Effect<void>;
}) {
  return PhoneNotifications.layer.pipe(
    Layer.provide(
      Layer.mergeAll(
        Layer.mock(SessionStore.SessionStore)({
          cookieName: "t3_session",
          legacyCookieName: undefined,
          streamChanges: Stream.empty,
          listActive: () =>
            Effect.map(
              DateTime.now,
              (now) =>
                Array.from(input.sessions, ([sessionId, hours]) => ({
                  sessionId,
                  expiresAt: DateTime.add(now, { hours }),
                  scopes: input.readOnly?.has(sessionId)
                    ? ["orchestration:read"]
                    : ["orchestration:read", "orchestration:operate"],
                })) as never,
            ).pipe(Effect.tap(() => input.afterList?.() ?? Effect.void)),
        }),
        Layer.mock(ServerEnvironment.ServerEnvironment)({
          getEnvironmentId: Effect.succeed(EnvironmentId.make("environment:one")),
        }),
        Layer.mock(FcmClient.FcmClient)({
          send: (message) => {
            input.sent.push(message);
            const reason = input.failing?.get(message.token);
            return reason === undefined
              ? Effect.void
              : Effect.fail(
                  new FcmClient.FcmError({ stage: "send", reason, status: 404, code: "CODE" }),
                );
          },
        }),
      ),
    ),
    Layer.provideMerge(
      ServerSecretStore.layer.pipe(
        Layer.provide(ServerConfig.layerTest(process.cwd(), { prefix: "t3-notifications-" })),
      ),
    ),
    Layer.provide(Layer.merge(NodeServices.layer, NodeCryptoLayer.layer)),
  );
}

const sha256 = (text: string) => NodeCrypto.createHash("sha256").update(text).digest("hex");

const decodeSealed = Schema.decodeUnknownSync(Schema.fromJsonString(PhoneNotificationSealed));
const phoneKey = NodeCrypto.randomBytes(32);

function unseal(data: Sent["data"]) {
  const bytes = Buffer.from(data.sealed!, "base64");
  const decipher = NodeCrypto.createDecipheriv("aes-256-gcm", phoneKey, bytes.subarray(0, 12));
  decipher.setAAD(
    Buffer.from(
      JSON.stringify([data.kind, data.environmentId, data.threadId, data.alertId, data.sentAt]),
    ),
  );
  decipher.setAuthTag(bytes.subarray(-16));
  return decodeSealed(
    Buffer.concat([decipher.update(bytes.subarray(12, -16)), decipher.final()]).toString(),
  );
}

const setSecret = Effect.fn(function* (name: string, value: string) {
  const secrets = yield* ServerSecretStore.ServerSecretStore;
  yield* secrets.set(name, new TextEncoder().encode(value));
});
const setKey = setSecret(SERVICE_ACCOUNT_SECRET, JSON.stringify(keyFile));

it.effect("sends each signed-in phone only the ids, under its newest pairing", () => {
  const sent: Array<Sent> = [];
  const sessions = new Map([
    [first, 1],
    [second, 1],
  ]);
  return Effect.gen(function* () {
    const service = yield* PhoneNotifications.PhoneNotifications;
    yield* service.register(first, { token: "phone", kinds: all });
    assert.isFalse(yield* service.canDeliver);
    yield* setKey;
    assert.isTrue(yield* service.canDeliver);
    // The same install paired again: the earlier pairing lets go of the token.
    yield* service.register(second, { token: "phone", kinds: all });
    assert.isNull((yield* service.status(first)).device);
    assert.deepStrictEqual(yield* service.status(second), {
      keyConfigured: true,
      projectId: "test-project",
      device: all,
    });
    yield* service.deliver(alert);
    assert.deepStrictEqual(
      sent.map((message) => message.data),
      [
        {
          kind: "finished",
          environmentId: EnvironmentId.make("environment:one"),
          threadId: alert.threadId,
          // SHA-256 of "run:1": ids can carry provider text.
          alertId: sha256("run:1"),
          sentAt: "0",
        },
      ],
    );
    yield* service.register(second, { token: "phone", kinds: { ...all, finished: false } });
    yield* service.deliver(alert);
    assert.strictEqual(sent.length, 1);
  }).pipe(Effect.provide(layerTest({ sent, sessions })));
});

const approval = {
  kind: "approval" as const,
  threadId: ThreadId.make("thread:one"),
  alertId: "mcp-elicitation:private-server",
};
const details = {
  title: "Private title",
  project: "private-project",
  detail: "git push origin private-branch",
  approval: {
    threadId: ThreadId.make("thread:one"),
    requestId: RuntimeRequestId.make("request:one"),
    fingerprint: "fingerprint",
  },
};

it.effect("shows Google ids only, and seals the rest for a phone with a key", () => {
  const sent: Array<Sent> = [];
  const third = AuthSessionId.make("session-third");
  const sessions = new Map([
    [first, 1],
    [second, 1],
    [third, 1],
  ]);
  let reads = 0;
  const read = Effect.sync(() => (reads++, details));
  return Effect.gen(function* () {
    const service = yield* PhoneNotifications.PhoneNotifications;
    yield* setKey;
    yield* service.register(first, { token: "old app", kinds: all });
    yield* service.deliver({ ...approval, details: read });
    // Nothing is read when no phone could be shown it.
    assert.strictEqual(reads, 0);

    const key = phoneKey.toString("base64url");
    yield* service.register(second, { token: "new app", kinds: all, key });
    yield* service.register(third, { token: "read only", kinds: all, key });
    sent.length = 0;
    yield* service.deliver({ ...approval, details: read });
    assert.strictEqual(reads, 1);

    const byToken = new Map(sent.map((message) => [message.token, message.data]));
    const plain = {
      kind: "approval" as const,
      environmentId: EnvironmentId.make("environment:one"),
      threadId: approval.threadId,
      alertId: sha256(approval.alertId),
      sentAt: "0",
    };
    assert.deepStrictEqual(byToken.get("old app"), plain);
    for (const token of ["new app", "read only"]) {
      const { sealed, ...readable } = byToken.get(token)!;
      assert.deepStrictEqual(readable, plain);
      assert.isString(sealed);
    }

    const { answer, ...shown } = unseal(byToken.get("new app")!);
    assert.deepStrictEqual(shown, {
      v: 1,
      title: "Private title",
      project: "private-project",
      detail: "git push origin private-branch",
    });
    assert.strictEqual(answer?.expiresAt, 4 * 60 * 60 * 1000);
    assert.notStrictEqual(answer?.allow, answer?.decline);
    assert.isUndefined(unseal(byToken.get("read only")!).answer);
    const readable = JSON.stringify(sent.map((message) => ({ ...message.data, sealed: "" })));
    for (const secret of ["private", "Private", answer!.allow, answer!.decline]) {
      assert.notInclude(readable, secret);
    }

    assert.strictEqual((yield* service.findAnswerGrant(answer!.allow))?.decision, "accept");
    assert.strictEqual((yield* service.findAnswerGrant(answer!.decline))?.decision, "decline");
    yield* service.unregister(second);
    assert.isUndefined(yield* service.findAnswerGrant(answer!.allow));
    // Registering again does not bring back what unregistering dropped.
    yield* service.register(second, { token: "new app", kinds: all, key });
    assert.isUndefined(yield* service.findAnswerGrant(answer!.allow));

    // Details that cannot be read still leave the alert.
    sent.length = 0;
    yield* service.deliver({ ...approval, details: Effect.fail({ _tag: "Unreadable" }) });
    assert.deepStrictEqual(
      sent.map((message) => message.data),
      [plain, plain, plain],
    );
  }).pipe(Effect.provide(layerTest({ sent, sessions, readOnly: new Set([third]) })));
});

it.effect("drops expired, revoked and unregistered devices", () => {
  const sent: Array<Sent> = [];
  const sessions = new Map([[first, -1]]);
  const failing = new Map<string, FcmClient.FcmError["reason"]>();
  return Effect.gen(function* () {
    const service = yield* PhoneNotifications.PhoneNotifications;
    yield* setKey;
    yield* service.register(first, { token: "expired", kinds: all });
    yield* service.register(second, { token: "revoked", kinds: all });
    yield* service.deliver(alert);
    assert.strictEqual(sent.length, 0);
    assert.isFalse(yield* service.canDeliver);

    sessions.set(first, 1);
    failing.set("uninstalled", "token_gone");
    yield* service.register(first, { token: "uninstalled", kinds: all });
    yield* service.deliver(alert);
    assert.strictEqual(sent.length, 1);
    assert.isNull((yield* service.status(first)).device);
  }).pipe(Effect.provide(layerTest({ sent, sessions, failing })));
});

it.effect("keeps a phone that registers while an alert goes out", () => {
  const sent: Array<Sent> = [];
  const sessions = new Map([[first, 1]]);
  let afterList = Effect.void;
  return Effect.gen(function* () {
    const service = yield* PhoneNotifications.PhoneNotifications;
    yield* setKey;
    yield* service.register(first, { token: "phone", kinds: all });
    afterList = service.register(second, { token: "new phone", kinds: all }).pipe(Effect.orDie);
    yield* service.deliver(alert);
    assert.deepStrictEqual((yield* service.status(second)).device, all);
  }).pipe(
    Effect.provide(layerTest({ sent, sessions, afterList: () => Effect.suspend(() => afterList) })),
  );
});

it.effect("says why a test notification could not be sent", () => {
  const sent: Array<Sent> = [];
  const failing = new Map<string, FcmClient.FcmError["reason"]>([["phone", "wrong_project"]]);
  return Effect.gen(function* () {
    const service = yield* PhoneNotifications.PhoneNotifications;
    const reason = service.sendTest(first).pipe(
      Effect.flip,
      Effect.map((error) => (error._tag === "PhoneNotificationTestError" ? error.reason : null)),
    );
    assert.strictEqual(yield* reason, "no_key");
    yield* setSecret(SERVICE_ACCOUNT_SECRET, "{}");
    assert.strictEqual(yield* reason, "invalid_key");
    yield* setKey;
    // A damaged device list is no devices, and the next registration replaces it.
    yield* setSecret(PhoneNotifications.DEVICES_SECRET, "not json");
    assert.strictEqual(yield* reason, "not_registered");
    yield* service.register(first, { token: "phone", kinds: all });
    assert.strictEqual(yield* reason, "wrong_project");
    failing.clear();
    yield* service.sendTest(first);
    assert.strictEqual(sent.at(-1)?.data.kind, "test");
    assert.isUndefined(sent.at(-1)?.data.threadId);
    yield* service.unregister(first);
    assert.strictEqual(yield* reason, "not_registered");
  }).pipe(Effect.provide(layerTest({ sent, sessions: new Map([[first, 1]]), failing })));
});

it("accepts only a service account key, naming the wrong field without quoting it", () => {
  assert.strictEqual(
    parseServiceAccount(JSON.stringify({ ...keyFile, token_uri: "https://elsewhere.example" }))
      .account?.projectId,
    "test-project",
  );
  for (const [text, problem] of [
    ["not json", "json"],
    [JSON.stringify({ ...keyFile, type: "authorized_user" }), "type"],
    [JSON.stringify({ ...keyFile, project_id: "" }), "project_id"],
    [JSON.stringify({ ...keyFile, client_email: 1 }), "client_email"],
    [JSON.stringify({ ...keyFile, private_key: "-----BEGIN PRIVATE KEY-----" }), "private_key"],
  ] as const) {
    assert.deepStrictEqual(parseServiceAccount(text), { problem });
  }
});
