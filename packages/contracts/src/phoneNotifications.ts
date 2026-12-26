import * as Schema from "effect/Schema";
import { EnvironmentId, ThreadId, TrimmedNonEmptyString } from "./baseSchemas.ts";

/** The notifications a phone can switch off one by one. */
export const PhoneNotificationKinds = Schema.Struct({
  needsYou: Schema.Boolean,
  finished: Schema.Boolean,
  failed: Schema.Boolean,
});
export type PhoneNotificationKinds = typeof PhoneNotificationKinds.Type;

/**
 * The whole `data` of the Firebase message a server sends a phone. It crosses Google's servers,
 * so it holds no title, prompt, path or project name.
 */
export const PhoneNotificationData = Schema.Struct({
  kind: Schema.Literals(["approval", "question", "finished", "failed", "test"]),
  environmentId: EnvironmentId,
  /** The thread to open; absent for a test. */
  threadId: Schema.optionalKey(ThreadId),
  /** The same for every send about one request or run, so a repeat can be dropped. */
  alertId: Schema.String,
  /** Epoch milliseconds, as a string because Firebase data values are strings. */
  sentAt: Schema.String,
});
export type PhoneNotificationData = typeof PhoneNotificationData.Type;

export const PhoneNotificationStatus = Schema.Struct({
  keyConfigured: Schema.Boolean,
  projectId: Schema.NullOr(Schema.String),
  /** What the calling device is registered for; null when it is not registered. */
  device: Schema.NullOr(PhoneNotificationKinds),
});
export type PhoneNotificationStatus = typeof PhoneNotificationStatus.Type;

export const PhoneNotificationRegisterInput = Schema.Struct({
  /** The device's Firebase registration token. */
  token: TrimmedNonEmptyString.check(Schema.isMaxLength(4096)),
  kinds: PhoneNotificationKinds,
});
export type PhoneNotificationRegisterInput = typeof PhoneNotificationRegisterInput.Type;

export class PhoneNotificationError extends Schema.TaggedError<PhoneNotificationError>()(
  "PhoneNotificationError",
  { operation: Schema.Literals(["status", "register", "unregister", "test"]) },
) {
  override get message(): string {
    return "The server could not read or save its notification settings.";
  }
}

export const PhoneNotificationTestFailureReason = Schema.Literals([
  "no_key",
  "invalid_key",
  "not_registered",
  "token_gone",
  "wrong_project",
  "denied",
  "unreachable",
  "rejected",
]);
export type PhoneNotificationTestFailureReason = typeof PhoneNotificationTestFailureReason.Type;

export class PhoneNotificationTestError extends Schema.TaggedError<PhoneNotificationTestError>()(
  "PhoneNotificationTestError",
  {
    reason: PhoneNotificationTestFailureReason,
    /** Google's error code, such as `PERMISSION_DENIED`. Never text from its response. */
    code: Schema.optionalKey(Schema.String),
  },
) {
  override get message(): string {
    return `The test notification was not sent (${this.reason}${this.code ? `, ${this.code}` : ""}).`;
  }
}
