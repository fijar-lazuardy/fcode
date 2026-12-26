// @effect-diagnostics nodeBuiltinImport:off - AES-GCM sealing needs node:crypto.
import * as NodeCrypto from "node:crypto";

import type { PhoneNotificationData, PhoneNotificationSealed } from "@t3tools/contracts";

const MAX_PLAINTEXT_BYTES = 2000;
const MAX_NAME_CHARS = 120;
const MAX_DETAIL_CHARS = 1000;
const CUT_MARK = "\n[... cut ...]\n";

/**
 * Takes out what could make a notification read other than the text is: control characters except
 * newline, and invisible or direction-changing format characters. A tab becomes a space so the
 * words around it stay apart.
 */
export const visibleText = (text: string) =>
  text
    .replace(/\r\n?|[\u2028\u2029]/g, "\n")
    .replaceAll("\t", " ")
    .replace(/[\p{Cf}\p{Cs}]|(?!\n)\p{Cc}/gu, "")
    .trim();

const oneLine = (text: string) => {
  // By code point, so a surrogate pair is never split.
  const chars = Array.from(visibleText(text).replaceAll("\n", " "));
  return chars.length <= MAX_NAME_CHARS
    ? chars.join("")
    : `${chars.slice(0, MAX_NAME_CHARS - 1).join("")}…`;
};

function middleOut(chars: ReadonlyArray<string>, max: number) {
  const kept = Math.max(0, max - CUT_MARK.length);
  const head = Math.ceil(kept * 0.6);
  return `${chars.slice(0, head).join("")}${CUT_MARK}${chars.slice(chars.length - (kept - head)).join("")}`;
}

/** The plaintext JSON, shortened until it fits in a Firebase message. */
export function sealedPlaintext(content: {
  readonly title: string;
  readonly project?: string | undefined;
  readonly detail?: string | undefined;
  readonly answer?: PhoneNotificationSealed["answer"];
}): string {
  const project = oneLine(content.project ?? "");
  const detail = Array.from(visibleText(content.detail ?? ""));
  let max = MAX_DETAIL_CHARS;
  for (;;) {
    const cut = detail.length > max;
    const value: PhoneNotificationSealed = {
      v: 1,
      ...(project === "" ? {} : { project }),
      title: oneLine(content.title),
      ...(detail.length === 0 ? {} : { detail: cut ? middleOut(detail, max) : detail.join("") }),
      ...(cut ? { detailCut: true } : {}),
      ...(content.answer === undefined ? {} : { answer: content.answer }),
    };
    const json = JSON.stringify(value);
    if (Buffer.byteLength(json) <= MAX_PLAINTEXT_BYTES || max <= CUT_MARK.length) return json;
    max = Math.floor(Math.min(max, detail.length) * 0.9);
  }
}

/** See `PhoneNotificationData.sealed` for the format. */
export function seal(input: {
  readonly key: string;
  readonly plaintext: string;
  readonly data: Pick<
    PhoneNotificationData,
    "kind" | "environmentId" | "threadId" | "alertId" | "sentAt"
  >;
  readonly iv?: Uint8Array;
}): string {
  const { kind, environmentId, threadId, alertId, sentAt } = input.data;
  const iv = input.iv ?? NodeCrypto.randomBytes(12);
  // Node reads base64url and base64 alike.
  const cipher = NodeCrypto.createCipheriv("aes-256-gcm", Buffer.from(input.key, "base64"), iv);
  cipher.setAAD(Buffer.from(JSON.stringify([kind, environmentId, threadId, alertId, sentAt])));
  return Buffer.concat([
    iv,
    cipher.update(input.plaintext, "utf8"),
    cipher.final(),
    cipher.getAuthTag(),
  ]).toString("base64");
}
