import { describe, expect, it } from "vite-plus/test";
import * as Schema from "effect/Schema";

import vector from "./phoneNotificationSealed.vector.json" with { type: "json" };
import {
  PhoneNotificationData,
  PhoneNotificationRegisterInput,
  PhoneNotificationSealed,
} from "./phoneNotifications.ts";

const decodeRegister = Schema.decodeUnknownSync(PhoneNotificationRegisterInput);
const decodeSealed = Schema.decodeUnknownSync(Schema.fromJsonString(PhoneNotificationSealed));
const decodeData = Schema.decodeUnknownSync(PhoneNotificationData);
const register = { token: "phone", kinds: { needsYou: true, finished: true, failed: true } };

describe("phone notifications", () => {
  it("takes a registration with or without a key, from a newer or older phone", () => {
    expect(decodeRegister(register)).toEqual(register);
    expect(decodeRegister({ ...register, later: true })).toEqual(register);
    for (const key of [vector.key, `${"+/".repeat(21)}A=`, "A".repeat(43)]) {
      expect(decodeRegister({ ...register, key }).key).toBe(key);
    }
    for (const key of ["", "A".repeat(42), "A".repeat(44), `${"+-".repeat(21)}A`]) {
      expect(() => decodeRegister({ ...register, key }), key).toThrow();
    }
  });

  it("matches the worked example the phone is tested against", () => {
    const data = decodeData({
      ...vector.data,
      sealed: vector.sealed,
    });
    expect(data.sealed).toBe(vector.sealed);
    expect(decodeSealed(vector.plaintext).answer?.allow).toBe("allow-token");
  });
});
