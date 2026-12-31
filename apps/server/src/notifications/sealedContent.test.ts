// @effect-diagnostics nodeBuiltinImport:off - decrypts what the module sealed.
import * as NodeCrypto from "node:crypto";

import { assert, it } from "@effect/vitest";
import { PhoneNotificationSealed } from "@t3tools/contracts";
import * as Schema from "effect/Schema";

import vector from "../../../../packages/contracts/src/phoneNotificationSealed.vector.json" with { type: "json" };
import { seal, sealedPlaintext } from "./sealedContent.ts";

const decode = Schema.decodeUnknownSync(Schema.fromJsonString(PhoneNotificationSealed));
const data = vector.data as Parameters<typeof seal>[0]["data"];

function open(sealed: string, aad: string) {
  const bytes = Buffer.from(sealed, "base64");
  const decipher = NodeCrypto.createDecipheriv(
    "aes-256-gcm",
    Buffer.from(vector.key, "base64"),
    bytes.subarray(0, 12),
  );
  decipher.setAAD(Buffer.from(aad));
  decipher.setAuthTag(bytes.subarray(-16));
  return Buffer.concat([decipher.update(bytes.subarray(12, -16)), decipher.final()]).toString();
}

it("seals the worked example, bound to every field beside it", () => {
  const input = { key: vector.key, plaintext: vector.plaintext, data };
  assert.strictEqual(seal({ ...input, iv: Buffer.from(vector.iv, "base64") }), vector.sealed);
  assert.strictEqual(open(vector.sealed, vector.aad), vector.plaintext);
  for (const field of ["kind", "environmentId", "threadId", "alertId", "sentAt"] as const) {
    const moved = { ...data, [field]: "other" };
    const aad = JSON.stringify([
      moved.kind,
      moved.environmentId,
      moved.threadId,
      moved.alertId,
      moved.sentAt,
    ]);
    assert.throws(() => open(vector.sealed, aad), undefined, undefined, field);
  }
  // A fresh IV each time.
  assert.notStrictEqual(seal(input), seal(input));
});

it("fits any text in a message, keeping the start and end of a command", () => {
  const command = `rm -rf build\n${'"\\ 😀\n'.repeat(3000)}git push --force`;
  const json = sealedPlaintext({
    title: "🧪".repeat(500),
    project: "😀".repeat(500),
    detail: command,
    answer: { allow: "a".repeat(43), decline: "b".repeat(43), expiresAt: 1_800_000_000_000 },
  });
  assert.isAtMost(Buffer.byteLength(json), 2000);
  const shown = decode(json);
  assert.isTrue(shown.detailCut);
  assert.isTrue(shown.detail?.startsWith("rm -rf build\n"));
  assert.isTrue(shown.detail?.endsWith("git push --force"));
  assert.include(shown.detail ?? "", "[... cut ...]");
  for (const text of [shown.title, shown.project ?? "", shown.detail ?? ""]) {
    assert.isTrue(text.isWellFormed());
  }
  assert.strictEqual(Array.from(shown.title).length, 120);
});

it("shows text as it is, without what would hide or reorder it", () => {
  assert.deepStrictEqual(
    decode(
      sealedPlaintext({
        title: " Fix\u0007 the\nbuild\u202e ",
        detail: "echo\tone\r\necho \u200btwo\u2028\u0000three\ud800",
      }),
    ),
    { v: 1, title: "Fix the build", detail: "echo one\necho two\nthree" },
  );
});
