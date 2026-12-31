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
 * so no title, prompt, path or project name is readable in it.
 */
export const PhoneNotificationData = Schema.Struct({
  kind: Schema.Literals(["approval", "question", "finished", "failed", "test"]),
  environmentId: EnvironmentId,
  /** The thread to open; absent for a test. */
  threadId: Schema.optionalKey(ThreadId),
  /**
   * The same for every send about one request or run, so a repeat can be dropped. A SHA-256 in
   * hex: request ids can carry provider text, such as the name of an MCP server.
   */
  alertId: Schema.String,
  /** Epoch milliseconds, as a string because Firebase data values are strings. */
  sentAt: Schema.String,
  // `PhoneNotificationSealed` as JSON, on thread alerts to a phone with a key:
  // base64(12-byte IV || AES-256-GCM ciphertext || 16-byte tag), with the additional data
  // JSON.stringify([kind, environmentId, threadId, alertId, sentAt]) of the values beside it.
  // Worked example: phoneNotificationSealed.vector.json.
  sealed: Schema.optionalKey(Schema.String),
});
export type PhoneNotificationData = typeof PhoneNotificationData.Type;

/** What `PhoneNotificationData.sealed` holds. The JSON is at most 2000 bytes of UTF-8. */
export const PhoneNotificationSealed = Schema.Struct({
  v: Schema.Literal(1),
  /** Absent when the thread has no project. */
  project: Schema.optionalKey(Schema.String),
  /** The thread's title. */
  title: Schema.String,
  /** The command or change an approval asks for, or the question. Absent for a finished turn. */
  detail: Schema.optionalKey(Schema.String),
  /** The middle of `detail` was left out; its start and end are kept. */
  detailCut: Schema.optionalKey(Schema.Boolean),
  /** Present when the approval can be answered from the notification. */
  answer: Schema.optionalKey(
    Schema.Struct({
      /** One token per button. Each pair works once. */
      allow: Schema.String,
      decline: Schema.String,
      /** Epoch milliseconds. */
      expiresAt: Schema.Number,
    }),
  ),
});
export type PhoneNotificationSealed = typeof PhoneNotificationSealed.Type;

/**
 * `POST` here on the environment's own address to answer from a notification. The token is the
 * only credential and goes in the body, never in a URL or header.
 */
export const PHONE_NOTIFICATION_ANSWER_PATH = "/api/phone-notifications/answer";

export const PhoneNotificationAnswerRequest = Schema.Struct({
  token: Schema.String.check(Schema.isMaxLength(128)),
});
export type PhoneNotificationAnswerRequest = typeof PhoneNotificationAnswerRequest.Type;

export const PhoneNotificationAnswerResult = Schema.Literals([
  "allowed",
  "declined",
  /** Someone answered first, or the other button was already used. */
  "already_answered",
  /** The token or the request no longer exists. */
  "expired",
  /** The request is not what the notification showed. */
  "changed",
  /** The phone's pairing may no longer answer. */
  "not_allowed",
  /** Nothing was answered; answer in the app. */
  "failed",
]);
export type PhoneNotificationAnswerResult = typeof PhoneNotificationAnswerResult.Type;

/**
 * Every reply, with status 200, or 400 and `failed` for a body that could not be read, or
 * 500 when the request may have been answered but that cannot be told. A reply without this `type` did
 * not come from this route, so it says nothing about the request.
 */
export const PhoneNotificationAnswerReply = Schema.Struct({
  type: Schema.Literal("t3.phone-notification-answer"),
  result: PhoneNotificationAnswerResult,
});
export type PhoneNotificationAnswerReply = typeof PhoneNotificationAnswerReply.Type;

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
  /**
   * 32 random bytes the phone made, in base64 or base64url, that alert text is sealed with. A
   * phone without it gets ids only.
   */
  key: Schema.optionalKey(
    Schema.String.check(Schema.isPattern(/^(?:[A-Za-z0-9+/]{43}|[A-Za-z0-9_-]{43})=?$/)),
  ),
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
