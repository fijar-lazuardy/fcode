// @effect-diagnostics nodeBuiltinImport:off - answer tokens are random bytes.
import * as NodeCrypto from "node:crypto";

import {
  AuthOrchestrationOperateScope,
  AuthSessionId,
  PhoneNotificationError,
  PhoneNotificationKinds,
  PhoneNotificationTestError,
  type PhoneNotificationAnswerResult,
  type PhoneNotificationData,
  type PhoneNotificationRegisterInput,
  type PhoneNotificationStatus,
  type RuntimeRequestId,
  type ThreadId,
} from "@t3tools/contracts";
import * as Context from "effect/Context";
import * as SecureRandom from "effect/crypto/SecureRandom";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import * as Schema from "effect/Schema";
import * as Semaphore from "effect/Semaphore";
import * as Stream from "effect/Stream";

import * as ServerSecretStore from "../auth/ServerSecretStore.ts";
import * as SessionStore from "../auth/SessionStore.ts";
import * as ServerEnvironment from "../environment/ServerEnvironment.ts";
import { type PhoneAlertDetails, sha256 } from "./alertContent.ts";
import * as FcmClient from "./FcmClient.ts";
import { seal, sealedPlaintext } from "./sealedContent.ts";
import { parseServiceAccount, SERVICE_ACCOUNT_SECRET } from "./serviceAccount.ts";

export const DEVICES_SECRET = "phone-notification-devices";

const Device = Schema.Struct({
  sessionId: AuthSessionId,
  token: Schema.String,
  kinds: PhoneNotificationKinds,
  key: Schema.optionalKey(Schema.String),
});
type Device = typeof Device.Type;
const DevicesJson = Schema.fromJsonString(Schema.Array(Device));
const decodeDevices = Schema.decodeUnknownOption(DevicesJson);
const encodeDevices = Schema.encodeSync(DevicesJson);

export interface PhoneAlert {
  readonly kind: Exclude<PhoneNotificationData["kind"], "test">;
  readonly threadId: ThreadId;
  readonly alertId: string;
  /** Read only when a phone with a key is about to be told. */
  readonly details?: Effect.Effect<PhoneAlertDetails | null, { readonly _tag: string }>;
}

/** One button of one notification. Kept in memory: a restart expires pending approvals anyway. */
export interface AnswerGrant {
  readonly tokenHash: string;
  readonly sessionId: AuthSessionId;
  readonly threadId: ThreadId;
  readonly requestId: RuntimeRequestId;
  readonly fingerprint: string;
  readonly decision: "accept" | "decline";
  readonly expiresAt: number;
  /** Shared by the two buttons: the token that was used, and what became of it. */
  readonly pair: { usedBy: string | null; result: PhoneNotificationAnswerResult | null };
}

const MAX_ANSWER_GRANTS = 2000;

const HOUR_SECONDS = 60 * 60;
const ttlSeconds = (kind: PhoneNotificationData["kind"]) =>
  kind === "approval" || kind === "question" ? 4 * HOUR_SECONDS : HOUR_SECONDS;

const wants = (kinds: PhoneNotificationKinds, kind: PhoneAlert["kind"]) =>
  kind === "finished" ? kinds.finished : kind === "failed" ? kinds.failed : kinds.needsYou;

/** Which phones to notify, and the sending itself. */
export class PhoneNotifications extends Context.Service<
  PhoneNotifications,
  {
    readonly status: (
      sessionId: AuthSessionId,
    ) => Effect.Effect<PhoneNotificationStatus, PhoneNotificationError>;
    readonly register: (
      sessionId: AuthSessionId,
      input: PhoneNotificationRegisterInput,
    ) => Effect.Effect<void, PhoneNotificationError>;
    readonly unregister: (sessionId: AuthSessionId) => Effect.Effect<void, PhoneNotificationError>;
    readonly sendTest: (
      sessionId: AuthSessionId,
    ) => Effect.Effect<void, PhoneNotificationTestError | PhoneNotificationError>;
    /** Whether a key is set and a device is registered, so an alert could go anywhere. */
    readonly canDeliver: Effect.Effect<boolean>;
    readonly deliver: (alert: PhoneAlert) => Effect.Effect<void>;
    /** Undefined when the token is unknown or expired, or its phone is no longer registered. */
    readonly findAnswerGrant: (
      token: string,
    ) => Effect.Effect<AnswerGrant | undefined, ServerSecretStore.SecretStoreError>;
  }
>()("t3/notifications/PhoneNotifications") {}

const make = Effect.gen(function* () {
  const secrets = yield* ServerSecretStore.ServerSecretStore;
  const sessions = yield* SessionStore.SessionStore;
  const environment = yield* ServerEnvironment.ServerEnvironment;
  const environmentId = yield* environment.getEnvironmentId;
  const fcm = yield* FcmClient.FcmClient;
  const random = yield* SecureRandom.SecureRandom;
  const writing = yield* Semaphore.make(1);
  /** By token hash, oldest first. */
  const grants = new Map<string, AnswerGrant>();

  const readSecret = (name: string) =>
    secrets.get(name).pipe(Effect.map(Option.map((bytes) => new TextDecoder().decode(bytes))));

  // Read on every use: the CLI sets and clears the key from another process.
  const readKey = readSecret(SERVICE_ACCOUNT_SECRET).pipe(
    Effect.map(Option.map(parseServiceAccount)),
  );

  const readDevices = readSecret(DEVICES_SECRET).pipe(
    Effect.flatMap(
      Option.match({
        onNone: () => Effect.succeed<ReadonlyArray<Device>>([]),
        onSome: (text) => {
          const devices = decodeDevices(text);
          return Option.isSome(devices)
            ? Effect.succeed(devices.value)
            : Effect.logWarning("ignoring unreadable notification device list").pipe(
                Effect.as<ReadonlyArray<Device>>([]),
              );
        },
      }),
    ),
  );

  const updateDevices = (change: (devices: ReadonlyArray<Device>) => ReadonlyArray<Device>) =>
    writing.withPermits(1)(
      Effect.gen(function* () {
        const devices = yield* readDevices;
        const next = change(devices);
        if (next === devices) return;
        yield* secrets.set(DEVICES_SECRET, new TextEncoder().encode(encodeDevices(next)));
      }),
    );

  const dropGrants = (sessionIds: ReadonlySet<AuthSessionId>) => {
    for (const [hash, grant] of grants) {
      if (sessionIds.has(grant.sessionId)) grants.delete(hash);
    }
  };

  const remove = (matches: (device: Device) => boolean) =>
    updateDevices((devices) => {
      if (!devices.some(matches)) return devices;
      dropGrants(new Set(devices.filter(matches).map((device) => device.sessionId)));
      return devices.filter((device) => !matches(device));
    });

  const asError =
    (operation: PhoneNotificationError["operation"]) =>
    <A, R>(effect: Effect.Effect<A, ServerSecretStore.SecretStoreError, R>) =>
      effect.pipe(
        Effect.tapError((error) =>
          Effect.logWarning("notification storage failed", { operation, error: error._tag }),
        ),
        Effect.mapError(() => new PhoneNotificationError({ operation })),
      );

  const mintAnswer = (
    sessionId: AuthSessionId,
    approval: NonNullable<PhoneAlertDetails["approval"]>,
    now: number,
  ) => {
    const expiresAt = now + ttlSeconds("approval") * 1000;
    const pair: AnswerGrant["pair"] = { usedBy: null, result: null };
    const mint = (decision: AnswerGrant["decision"]) => {
      const token = NodeCrypto.randomBytes(32).toString("base64url");
      const tokenHash = sha256(token);
      grants.set(tokenHash, { ...approval, tokenHash, sessionId, decision, expiresAt, pair });
      return token;
    };
    const answer = { allow: mint("accept"), decline: mint("decline"), expiresAt };
    // All live equally long, so the oldest entries are the expired ones.
    for (const hash of grants.keys()) {
      if (grants.size <= MAX_ANSWER_GRANTS) break;
      grants.delete(hash);
    }
    return answer;
  };

  const post = Effect.fnUntraced(function* (
    account: Parameters<FcmClient.FcmClient["Service"]["send"]>[0]["account"],
    device: Device,
    alert: Pick<PhoneNotificationData, "kind" | "threadId" | "alertId">,
    content?: { readonly details: PhoneAlertDetails; readonly mayAnswer: boolean },
  ) {
    const now = (yield* DateTime.now).epochMilliseconds;
    const data: PhoneNotificationData = {
      kind: alert.kind,
      environmentId,
      ...(alert.threadId === undefined ? {} : { threadId: alert.threadId }),
      alertId: sha256(alert.alertId),
      sentAt: String(now),
    };
    let sealed: string | undefined;
    if (device.key !== undefined && content !== undefined) {
      const { approval, ...shown } = content.details;
      const key = device.key;
      sealed = yield* Effect.try({
        try: () =>
          seal({
            key,
            data,
            plaintext: sealedPlaintext({
              ...shown,
              answer:
                approval !== undefined && content.mayAnswer
                  ? mintAnswer(device.sessionId, approval, now)
                  : undefined,
            }),
          }),
        catch: () => null,
      }).pipe(
        Effect.catch(() =>
          Effect.logWarning("notification details not sealed").pipe(Effect.as(undefined)),
        ),
      );
    }
    yield* fcm
      .send({
        account,
        token: device.token,
        ttlSeconds: ttlSeconds(alert.kind),
        data: sealed === undefined ? data : { ...data, sealed },
      })
      .pipe(
        Effect.tapError((error) =>
          error.reason === "token_gone"
            ? // The token too, so one refreshed during the send stays.
              remove(
                (row) => row.sessionId === device.sessionId && row.token === device.token,
              ).pipe(Effect.ignore)
            : Effect.void,
        ),
      );
  });

  const status: PhoneNotifications["Service"]["status"] = Effect.fn("PhoneNotifications.status")(
    function* (sessionId) {
      const key = Option.getOrUndefined(yield* readKey);
      const device = (yield* readDevices).find((row) => row.sessionId === sessionId);
      return {
        keyConfigured: key?.account !== undefined,
        projectId: key?.account?.projectId ?? null,
        device: device?.kinds ?? null,
      };
    },
    asError("status"),
  );

  const register: PhoneNotifications["Service"]["register"] = Effect.fn(
    "PhoneNotifications.register",
  )(function* (sessionId, { token, kinds, key }) {
    // A token is one app install, so an earlier pairing of the same phone lets go of it.
    yield* updateDevices((devices) => {
      dropGrants(
        new Set(
          devices
            .filter((row) => row.token === token && row.sessionId !== sessionId)
            .map((row) => row.sessionId),
        ),
      );
      return [
        ...devices.filter((row) => row.sessionId !== sessionId && row.token !== token),
        { sessionId, token, kinds, ...(key === undefined ? {} : { key }) },
      ];
    });
  }, asError("register"));

  const unregister: PhoneNotifications["Service"]["unregister"] = Effect.fn(
    "PhoneNotifications.unregister",
  )(function* (sessionId) {
    yield* remove((row) => row.sessionId === sessionId);
  }, asError("unregister"));

  const sendTest: PhoneNotifications["Service"]["sendTest"] = Effect.fn(
    "PhoneNotifications.sendTest",
  )(function* (sessionId) {
    const failed = (reason: PhoneNotificationTestError["reason"], code: string | null = null) =>
      new PhoneNotificationTestError({ reason, ...(code === null ? {} : { code }) });
    const key = Option.getOrUndefined(yield* readKey.pipe(asError("test")));
    if (key === undefined) return yield* failed("no_key");
    if (key.account === undefined) return yield* failed("invalid_key");
    const device = (yield* readDevices.pipe(asError("test"))).find(
      (row) => row.sessionId === sessionId,
    );
    if (device === undefined) return yield* failed("not_registered");
    const alertId = yield* random.uuidV4().pipe(Effect.orDie);
    yield* post(key.account, device, { kind: "test", alertId }).pipe(
      Effect.tapError((error) =>
        Effect.logWarning("test notification failed", {
          stage: error.stage,
          status: error.status,
          code: error.code,
        }),
      ),
      Effect.mapError((error) => failed(error.reason, error.code)),
    );
  });

  const canDeliver: PhoneNotifications["Service"]["canDeliver"] = Effect.gen(function* () {
    if ((yield* readDevices).length === 0) return false;
    return Option.getOrUndefined(yield* readKey)?.account !== undefined;
  }).pipe(Effect.orElseSucceed(() => false));

  const deliver: PhoneNotifications["Service"]["deliver"] = Effect.fn("PhoneNotifications.deliver")(
    function* (alert) {
      const account = Option.getOrUndefined(yield* readKey)?.account;
      const devices = yield* readDevices;
      if (account === undefined || devices.length === 0) return;
      const now = yield* DateTime.now;
      // `listActive` keeps an expired session while its socket is open.
      const active = new Map(
        (yield* sessions.listActive())
          .filter((session) => DateTime.isGreaterThan(session.expiresAt, now))
          .map((session) => [session.sessionId, session.scopes]),
      );
      // Only rows read before the sessions: a phone that registered since is not stale.
      const stale = new Set(
        devices.filter((row) => !active.has(row.sessionId)).map((row) => row.sessionId),
      );
      yield* remove((row) => stale.has(row.sessionId));
      const targets = devices.filter(
        (row) => active.has(row.sessionId) && wants(row.kinds, alert.kind),
      );
      // No phone to seal for, nothing to read. A failed read still sends the plain alert.
      const details =
        alert.details === undefined || !targets.some((device) => device.key !== undefined)
          ? null
          : yield* alert.details.pipe(
              Effect.catchCause(() =>
                Effect.logWarning("notification details not read", {
                  threadId: alert.threadId,
                }).pipe(Effect.as(null)),
              ),
            );
      yield* Effect.forEach(
        targets,
        (device) =>
          post(
            account,
            device,
            alert,
            details === null
              ? undefined
              : {
                  details,
                  mayAnswer:
                    active.get(device.sessionId)?.includes(AuthOrchestrationOperateScope) === true,
                },
          ).pipe(
            Effect.catchTags({
              FcmError: (error) =>
                Effect.logWarning("notification not sent", {
                  threadId: alert.threadId,
                  stage: error.stage,
                  reason: error.reason,
                  status: error.status,
                  code: error.code,
                }),
            }),
          ),
        { concurrency: 4, discard: true },
      );
    },
    Effect.catch((error) =>
      Effect.logWarning("notification delivery failed", { error: error._tag }),
    ),
  );

  const findAnswerGrant: PhoneNotifications["Service"]["findAnswerGrant"] = Effect.fn(
    "PhoneNotifications.findAnswerGrant",
  )(function* (token) {
    const grant = grants.get(sha256(token));
    if (grant === undefined || grant.expiresAt <= (yield* DateTime.now).epochMilliseconds) {
      return undefined;
    }
    const devices = yield* readDevices;
    return devices.some((row) => row.sessionId === grant.sessionId) ? grant : undefined;
  });

  yield* sessions.streamChanges.pipe(
    Stream.runForEach((change) =>
      change.type === "clientRemoved"
        ? Effect.sync(() => dropGrants(new Set([change.sessionId]))).pipe(
            Effect.andThen(remove((row) => row.sessionId === change.sessionId)),
            Effect.catch((error) =>
              Effect.logWarning("notification storage failed", { error: error._tag }),
            ),
          )
        : Effect.void,
    ),
    Effect.forkScoped,
  );

  return PhoneNotifications.of({
    status,
    register,
    unregister,
    sendTest,
    canDeliver,
    deliver,
    findAnswerGrant,
  });
});

export const layer = Layer.effect(PhoneNotifications, make);
