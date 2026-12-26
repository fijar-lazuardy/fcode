// @effect-diagnostics nodeBuiltinImport:off - RS256 signing and key hashing need node:crypto.
import * as NodeCrypto from "node:crypto";

import type { PhoneNotificationData } from "@t3tools/contracts";
import * as Context from "effect/Context";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import * as Schedule from "effect/Schedule";
import * as Schema from "effect/Schema";
import * as Semaphore from "effect/Semaphore";
import * as FetchHttpClient from "effect/http/FetchHttpClient";
import * as HttpClient from "effect/http/HttpClient";
import * as HttpClientRequest from "effect/http/HttpClientRequest";
import type * as HttpClientResponse from "effect/http/HttpClientResponse";

import type { ServiceAccount } from "./serviceAccount.ts";

const STAGE_TIMEOUT = "10 seconds";
const ACCESS_TOKEN_TTL_MS = 50 * 60 * 1000;
const RETRIES = Schedule.exponential("500 millis").pipe(Schedule.upTo({ times: 2 }));
const TOKEN_URL = "https://oauth2.googleapis.com/token";

const encodeJson = Schema.encodeSync(Schema.fromJsonString(Schema.Unknown));
const decodeAccessToken = Schema.decodeUnknownOption(
  Schema.Struct({ access_token: Schema.NonEmptyString }),
);
const decodeTokenError = Schema.decodeUnknownOption(Schema.Struct({ error: Schema.String }));
const decodeSendError = Schema.decodeUnknownOption(
  Schema.Struct({
    error: Schema.Struct({
      status: Schema.optional(Schema.String),
      details: Schema.optional(
        Schema.Array(
          Schema.Struct({
            "@type": Schema.optional(Schema.String),
            errorCode: Schema.optional(Schema.String),
          }),
        ),
      ),
    }),
  }),
);

/**
 * Carries no cause on purpose: transport and decode errors quote the request, which holds the
 * assertion, the access token and the device token.
 */
export class FcmError extends Schema.TaggedError<FcmError>()("FcmError", {
  stage: Schema.Literals(["authorize", "send"]),
  reason: Schema.Literals([
    "invalid_key",
    "token_gone",
    "wrong_project",
    "denied",
    "unreachable",
    "rejected",
  ]),
  status: Schema.NullOr(Schema.Number),
  code: Schema.NullOr(Schema.String),
}) {
  override get message() {
    return `FCM ${this.stage} failed: ${this.reason}.`;
  }
}

export class FcmClient extends Context.Service<
  FcmClient,
  {
    readonly send: (input: {
      readonly account: ServiceAccount;
      readonly token: string;
      readonly data: PhoneNotificationData;
      readonly ttlSeconds: number;
    }) => Effect.Effect<void, FcmError>;
  }
>()("t3/notifications/FcmClient") {}

/** An error code is an identifier; anything else in that field is not repeated. */
const errorCode = (value: string | undefined) =>
  value !== undefined && /^[A-Za-z_]{1,64}$/.test(value) ? value : null;

const isTransient = (error: FcmError) =>
  error.status === null
    ? error.reason === "unreachable"
    : error.status === 429 || error.status >= 500;

function signAssertion(account: ServiceAccount, issuedAt: number): string {
  const part = (value: unknown) => Buffer.from(encodeJson(value)).toString("base64url");
  const unsigned = `${part({ alg: "RS256", typ: "JWT" })}.${part({
    iss: account.clientEmail,
    scope: "https://www.googleapis.com/auth/firebase.messaging",
    aud: TOKEN_URL,
    iat: issuedAt,
    exp: issuedAt + 3600,
  })}`;
  const signature = NodeCrypto.sign("RSA-SHA256", Buffer.from(unsigned), account.privateKey);
  return `${unsigned}.${signature.toString("base64url")}`;
}

const make = Effect.gen(function* () {
  const client = yield* HttpClient.HttpClient;
  const authorizing = yield* Semaphore.make(1);
  let cached: { keyHash: string; accessToken: string; expiresAt: number } | null = null;

  const execute = (stage: FcmError["stage"], request: HttpClientRequest.HttpClientRequest) =>
    client.execute(request).pipe(
      // A redirect would carry the body to a host other than the one named here.
      Effect.provideService(FetchHttpClient.RequestInit, { redirect: "error" }),
      Effect.timeout(STAGE_TIMEOUT),
      Effect.mapError(
        () => new FcmError({ stage, reason: "unreachable", status: null, code: null }),
      ),
    );

  const body = (response: HttpClientResponse.HttpClientResponse) =>
    response.json.pipe(
      Effect.timeout(STAGE_TIMEOUT),
      Effect.orElseSucceed(() => null),
    );

  const requestAccessToken = Effect.fnUntraced(function* (account: ServiceAccount) {
    const now = yield* DateTime.now;
    const assertion = yield* Effect.try({
      try: () => signAssertion(account, Math.floor(now.epochMilliseconds / 1000)),
      catch: () =>
        new FcmError({ stage: "authorize", reason: "invalid_key", status: null, code: null }),
    });
    const response = yield* execute(
      "authorize",
      HttpClientRequest.post(TOKEN_URL).pipe(
        HttpClientRequest.bodyUrlParams({
          grant_type: "urn:ietf:params:oauth:grant-type:jwt-bearer",
          assertion,
        }),
      ),
    );
    const json = yield* body(response);
    const decoded = decodeAccessToken(json);
    if (response.status === 200 && Option.isSome(decoded)) return decoded.value.access_token;
    const code = errorCode(Option.getOrUndefined(decodeTokenError(json))?.error);
    return yield* new FcmError({
      stage: "authorize",
      reason:
        response.status === 400 || response.status === 401
          ? "invalid_key"
          : response.status === 403
            ? "denied"
            : response.status >= 500
              ? "unreachable"
              : "rejected",
      status: response.status,
      code,
    });
  });

  const accessToken = (account: ServiceAccount, keyHash: string) =>
    authorizing.withPermits(1)(
      Effect.gen(function* () {
        const now = (yield* DateTime.now).epochMilliseconds;
        if (cached?.keyHash === keyHash && cached.expiresAt > now) return cached.accessToken;
        const token = yield* requestAccessToken(account);
        cached = { keyHash, accessToken: token, expiresAt: now + ACCESS_TOKEN_TTL_MS };
        return token;
      }),
    );

  const sendOnce = Effect.fnUntraced(function* (
    input: Parameters<FcmClient["Service"]["send"]>[0],
  ) {
    const keyHash = NodeCrypto.createHash("sha256")
      .update(`${input.account.projectId}\0${input.account.clientEmail}\0`)
      .update(input.account.privateKey)
      .digest("hex");
    const bearer = yield* accessToken(input.account, keyHash);
    const response = yield* execute(
      "send",
      HttpClientRequest.post(
        `https://fcm.googleapis.com/v1/projects/${encodeURIComponent(input.account.projectId)}/messages:send`,
      ).pipe(
        HttpClientRequest.bearerToken(bearer),
        HttpClientRequest.bodyJsonUnsafe({
          message: {
            token: input.token,
            data: input.data,
            android: { priority: "HIGH", ttl: `${input.ttlSeconds}s` },
          },
        }),
      ),
    );
    if (response.status >= 200 && response.status < 300) return;
    if (response.status === 401) cached = null;
    const error = Option.getOrUndefined(decodeSendError(yield* body(response)))?.error;
    const fcmCode = errorCode(
      error?.details?.find(
        (detail) => detail["@type"] === "type.googleapis.com/google.firebase.fcm.v1.FcmError",
      )?.errorCode,
    );
    return yield* new FcmError({
      stage: "send",
      reason:
        fcmCode === "UNREGISTERED"
          ? "token_gone"
          : fcmCode === "SENDER_ID_MISMATCH"
            ? "wrong_project"
            : response.status === 401 || response.status === 403
              ? "denied"
              : response.status >= 500
                ? "unreachable"
                : "rejected",
      status: response.status,
      code: fcmCode ?? errorCode(error?.status),
    });
  });

  return FcmClient.of({
    send: Effect.fn("FcmClient.send")((input) =>
      sendOnce(input).pipe(Effect.retry({ schedule: RETRIES, while: isTransient })),
    ),
  });
});

export const layer = Layer.effect(FcmClient, make);
