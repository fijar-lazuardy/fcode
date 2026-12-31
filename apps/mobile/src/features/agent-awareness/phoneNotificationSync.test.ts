import { describe, expect, it } from "vite-plus/test";

import type { PhoneNotificationPreferences } from "../../persistence/mobile-preferences";
import {
  answerAddresses,
  createPhoneNotificationSync,
  DEFAULT_PHONE_NOTIFICATION_PREFERENCES,
  type NativePhoneNotificationState,
  type PhoneNotificationServer,
} from "./phoneNotificationSync";

const server = (environmentId: string, patch: Partial<PhoneNotificationServer> = {}) => ({
  environmentId,
  label: `Server ${environmentId}`,
  enabled: true,
  connected: true,
  supported: true,
  addresses: [`http://${environmentId}.local:3773`],
  ...patch,
});

function harness(initial: Partial<PhoneNotificationPreferences> = {}) {
  const calls: string[] = [];
  const native: NativePhoneNotificationState[] = [];
  const state = {
    preferences: { ...DEFAULT_PHONE_NOTIFICATION_PREFERENCES, ...initial },
    servers: [server("a")] as ReadonlyArray<PhoneNotificationServer>,
    allowed: true,
    reachable: true,
    token: "token-1",
    keys: new Map<string, string>(),
    keyFails: false,
    registeredKeys: [] as Array<string | undefined>,
    onRegister: () => {},
  };
  const sync = createPhoneNotificationSync({
    preferences: () => state.preferences,
    servers: () => state.servers,
    savePreferences: async (change) => {
      state.preferences = change(state.preferences);
    },
    allowed: async () => state.allowed,
    getToken: async () => {
      calls.push("token");
      return state.token;
    },
    deleteToken: async () => {
      calls.push("delete token");
    },
    tokenFailed: () => {},
    register: async (id, input) => {
      calls.push(`register ${id} ${input.token} finished=${input.kinds.finished}`);
      state.registeredKeys.push(input.key);
      state.onRegister();
      return state.reachable;
    },
    unregister: async (id) => {
      calls.push(`unregister ${id}`);
      return state.reachable;
    },
    configureNative: (next) => native.push(next),
    key: (id) => {
      if (state.keyFails) return null;
      if (!state.keys.has(id)) state.keys.set(id, `key-${id}`);
      return state.keys.get(id) ?? null;
    },
    keepKeys: (ids) => {
      for (const id of state.keys.keys()) if (!ids.includes(id)) state.keys.delete(id);
    },
  });
  const took = () => calls.splice(0);
  return { sync, state, native, took };
}

describe("phone notification sync", () => {
  it("asks Firebase for nothing until turned on", async () => {
    const { sync, took, native } = harness();
    await sync.sync();
    expect(took()).toEqual([]);
    expect(native.at(-1)?.enabled).toBe(false);
  });

  it("registers once, and again after a reconnect, a choice or a new token", async () => {
    const { sync, state, took } = harness({ enabled: true });
    await sync.sync();
    expect(took()).toEqual(["token", "register a token-1 finished=true"]);
    await sync.sync();
    expect(took()).toEqual([]);

    state.servers = [server("a", { connected: false })];
    await sync.sync();
    state.servers = [server("a")];
    await sync.sync();
    expect(took()).toEqual(["register a token-1 finished=true"]);

    state.preferences = { ...state.preferences, finished: false };
    await sync.sync();
    expect(took()).toEqual(["register a token-1 finished=false"]);

    sync.tokenChanged("token-2");
    await sync.sync();
    expect(took()).toEqual(["register a token-2 finished=false"]);
  });

  it("registers a server added later and skips one that cannot notify", async () => {
    const { sync, state, took, native } = harness({ enabled: true });
    state.servers = [server("a", { supported: false })];
    await sync.sync();
    expect(took()).toEqual([]);
    state.servers = [...state.servers, server("b")];
    await sync.sync();
    expect(took()).toEqual(["token", "register b token-1 finished=true"]);
    expect(native.at(-1)?.environments).toEqual({ a: "Server a", b: "Server b" });
  });

  it("retries a failed registration only when asked", async () => {
    const { sync, state, took } = harness({ enabled: true });
    state.reachable = false;
    await sync.sync();
    await sync.sync();
    expect(took()).toEqual(["token", "register a token-1 finished=true"]);
    state.reachable = true;
    await sync.retry();
    expect(took()).toEqual(["register a token-1 finished=true"]);
  });

  it("turns off natively at once, and unregisters an offline server when it returns", async () => {
    const { sync, state, took, native } = harness({ enabled: true });
    state.servers = [server("a"), server("b")];
    await sync.sync();
    took();

    state.preferences = { ...state.preferences, enabled: false };
    state.servers = [server("a"), server("b", { connected: false })];
    const done = sync.sync();
    expect(native.at(-1)?.enabled).toBe(false);
    await done;
    expect(took()).toEqual(["unregister a", "delete token"]);
    expect(state.preferences.servers).toEqual(["b"]);
    expect(state.preferences.hasToken).toBe(false);

    state.servers = [server("a"), server("b")];
    await sync.sync();
    expect(took()).toEqual(["unregister b"]);
    expect(state.preferences.servers).toEqual([]);
  });

  it("unregisters while Android's permission is withdrawn and registers when it returns", async () => {
    const { sync, state, took } = harness({ enabled: true });
    await sync.sync();
    took();
    state.allowed = false;
    await sync.sync();
    expect(took()).toEqual(["unregister a"]);
    state.allowed = true;
    await sync.sync();
    expect(took()).toEqual(["register a token-1 finished=true"]);
  });

  it("unregisters a server before removing it and keeps the token for the rest", async () => {
    const { sync, state, took, native } = harness({ enabled: true });
    state.servers = [server("a"), server("b")];
    await sync.sync();
    took();
    await sync.removeServer("a", async () => {
      expect(took()).toEqual(["unregister a"]);
      state.servers = [server("b")];
    });
    await sync.sync();
    expect(took()).toEqual([]);
    expect(state.preferences.servers).toEqual(["b"]);
    expect(native.at(-1)?.environments).toEqual({ b: "" });
  });

  it("deletes a refused token only between registrations, then registers a new one", async () => {
    const { sync, state, took } = harness({ enabled: true });
    let renewed: Promise<void> | undefined;
    state.onRegister = () => {
      state.onRegister = () => {};
      state.token = "token-2";
      renewed = sync.renewToken();
      // The registration under way must finish before its token goes.
      expect(took()).toEqual(["token", "register a token-1 finished=true"]);
    };
    await sync.sync();
    await renewed;
    expect(took()).toEqual(["delete token", "token", "register a token-2 finished=true"]);
  });

  it("asks Firebase again after being off, whatever token was reported meanwhile", async () => {
    const { sync, state, took } = harness();
    await sync.sync();
    sync.tokenChanged("deleted-token");
    state.preferences = { ...state.preferences, enabled: true };
    await sync.sync();
    expect(took()).toEqual(["token", "register a token-1 finished=true"]);
  });

  it("registers each server with its key, again when the key changes", async () => {
    const { sync, state, took, native } = harness({ enabled: true });
    await sync.sync();
    expect(state.registeredKeys).toEqual(["key-a"]);
    took();
    state.keys.set("a", "new-key");
    await sync.sync();
    expect(took()).toEqual(["register a token-1 finished=true"]);
    expect(state.registeredKeys).toEqual(["key-a", "new-key"]);
    // The key is for the server alone, never for what is saved on the phone.
    expect(JSON.stringify([native, state.preferences])).not.toContain("key");
  });

  it("registers without a key when none can be made", async () => {
    const { sync, state, took } = harness({ enabled: true });
    state.keyFails = true;
    await sync.sync();
    expect(took()).toEqual(["token", "register a token-1 finished=true"]);
    expect(state.registeredKeys).toEqual([undefined]);
  });

  it("deletes a server's key with the server, and every key on turning off", async () => {
    const { sync, state } = harness({ enabled: true });
    state.servers = [server("a"), server("b")];
    await sync.sync();
    expect([...state.keys.keys()]).toEqual(["a", "b"]);

    await sync.removeServer("a", async () => {
      state.servers = [server("b")];
    });
    await sync.sync();
    expect([...state.keys.keys()]).toEqual(["b"]);

    state.preferences = { ...state.preferences, enabled: false };
    await sync.sync();
    expect([...state.keys.keys()]).toEqual([]);
  });

  it("asks nothing of a server too old to notify", async () => {
    const { sync, state, took } = harness({ enabled: true });
    state.servers = [server("a", { supported: false })];
    await sync.sync();
    expect(took()).toEqual([]);
    expect(state.registeredKeys).toEqual([]);
  });

  it("hands over new addresses without registering again", async () => {
    const { sync, state, took, native } = harness({ enabled: true });
    await sync.sync();
    took();
    state.servers = [server("a", { addresses: ["https://a.example"] })];
    await sync.sync();
    expect(took()).toEqual([]);
    expect(native.at(-1)?.addresses).toEqual({ a: ["https://a.example"] });
  });

  it("keeps only http addresses, the first one given once", () => {
    expect(
      answerAddresses([
        "http://desk.local:3773/",
        null,
        "ws://desk.local",
        "http://desk.local:3773",
        "HTTPS://desk.example",
      ]),
    ).toEqual(["http://desk.local:3773", "https://desk.example"]);
  });

  it("does not let a switched-off server notify", async () => {
    const { sync, state, native } = harness({ enabled: true });
    state.servers = [server("a"), server("b", { enabled: false, connected: false })];
    await sync.sync();
    expect(native.at(-1)?.environments).toEqual({ a: "Server a" });
  });
});
