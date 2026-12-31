import { describe, expect, it } from "@effect/vitest";
import * as Effect from "effect/Effect";
import { vi } from "vite-plus/test";

vi.mock("react-native", () => ({
  Platform: { OS: "ios" },
}));

vi.mock("expo-secure-store", () => ({
  deleteItemAsync: vi.fn(),
  getItemAsync: vi.fn(),
  setItemAsync: vi.fn(),
}));

import { CONNECTION_CATALOG_KEY, LEGACY_CONNECTIONS_KEY, make } from "./catalog-store";
import * as MobileSecureStorage from "../persistence/mobile-secure-storage";

function makeStorage(initial: Readonly<Record<string, string>>) {
  const values = new Map(Object.entries(initial));
  const deleted: Array<string> = [];
  const storage = MobileSecureStorage.MobileSecureStorage.of({
    getItem: (key) => Effect.sync(() => values.get(key) ?? null),
    setItem: (key, value) =>
      Effect.sync(() => {
        values.set(key, value);
      }),
    removeItem: (key) =>
      Effect.sync(() => {
        deleted.push(key);
        values.delete(key);
      }),
  });
  return { deleted, storage, values };
}

describe("mobile connection catalog storage", () => {
  it.effect("recovers from a corrupt current catalog", () =>
    Effect.gen(function* () {
      const memory = makeStorage({
        [CONNECTION_CATALOG_KEY]: "{not-json",
      });
      const catalog = yield* make().pipe(
        Effect.provideService(MobileSecureStorage.MobileSecureStorage, memory.storage),
      );

      expect((yield* catalog.read).targets).toEqual([]);
      expect(memory.deleted).toEqual([CONNECTION_CATALOG_KEY]);
    }),
  );

  it.effect("replaces and removes a corrupt legacy catalog", () =>
    Effect.gen(function* () {
      const memory = makeStorage({
        [LEGACY_CONNECTIONS_KEY]: JSON.stringify({ connections: [{ invalid: true }] }),
      });
      const catalog = yield* make().pipe(
        Effect.provideService(MobileSecureStorage.MobileSecureStorage, memory.storage),
      );

      expect((yield* catalog.read).targets).toEqual([]);
      expect(memory.deleted).toEqual([LEGACY_CONNECTIONS_KEY]);
      expect(memory.values.has(CONNECTION_CATALOG_KEY)).toBe(true);
    }),
  );

  it.effect("falls back to valid legacy data when the current catalog is corrupt", () =>
    Effect.gen(function* () {
      const memory = makeStorage({
        [CONNECTION_CATALOG_KEY]: "{not-json",
        [LEGACY_CONNECTIONS_KEY]: JSON.stringify({
          connections: [
            {
              environmentId: "legacy-environment",
              environmentLabel: "Legacy",
              pairingUrl: "https://legacy.example.test/pair",
              displayUrl: "https://legacy.example.test",
              httpBaseUrl: "https://legacy.example.test",
              wsBaseUrl: "wss://legacy.example.test",
              bearerToken: "legacy-token",
              authenticationMethod: "bearer",
            },
          ],
        }),
      });
      const catalog = yield* make().pipe(
        Effect.provideService(MobileSecureStorage.MobileSecureStorage, memory.storage),
      );

      expect((yield* catalog.read).targets).toHaveLength(1);
      expect(memory.deleted).toEqual([CONNECTION_CATALOG_KEY, LEGACY_CONNECTIONS_KEY]);

      yield* catalog.update((document) => document);
      expect(memory.values.has(CONNECTION_CATALOG_KEY)).toBe(true);
      expect(memory.values.has(LEGACY_CONNECTIONS_KEY)).toBe(false);
    }),
  );

  it.effect("keeps every direct connection of a catalog that also holds relay entries", () =>
    Effect.gen(function* () {
      const bearer = (environmentId: string, connectionId: string) => ({
        _tag: "BearerConnectionTarget",
        environmentId,
        label: environmentId,
        connectionId,
      });
      const profile = (environmentId: string, connectionId: string) => ({
        _tag: "BearerConnectionProfile",
        connectionId,
        environmentId,
        label: environmentId,
        httpBaseUrl: `https://${environmentId}.example.test/`,
        wsBaseUrl: `wss://${environmentId}.example.test/`,
      });
      const relay = (environmentId: string) => ({
        _tag: "RelayConnectionTarget",
        environmentId,
        label: environmentId,
      });
      const memory = makeStorage({
        [CONNECTION_CATALOG_KEY]: JSON.stringify({
          schemaVersion: 1,
          targets: [
            bearer("paired", "bearer:paired"),
            relay("paired"),
            bearer("paired", "learned:paired"),
            relay("cloud-only"),
            bearer("other", "bearer:other"),
          ],
          profiles: [
            profile("paired", "bearer:paired"),
            { ...profile("paired", "learned:paired"), learned: true, authorization: "t3-connect" },
            profile("other", "bearer:other"),
          ],
          credentials: [
            {
              connectionId: "bearer:paired",
              credential: { _tag: "BearerConnectionCredential", token: "paired-token" },
            },
            {
              connectionId: "bearer:other",
              credential: {
                _tag: "DpopConnectionCredential",
                accessToken: "other-token",
                expiresAtEpochMs: 1,
              },
            },
          ],
          remoteDpopTokens: [{ environmentId: "cloud-only" }],
        }),
      });
      const catalog = yield* make().pipe(
        Effect.provideService(MobileSecureStorage.MobileSecureStorage, memory.storage),
      );
      const document = yield* catalog.read;

      expect(document.targets.map((target) => [target.environmentId, target._tag])).toEqual([
        ["paired", "BearerConnectionTarget"],
        ["other", "BearerConnectionTarget"],
      ]);
      expect(document.profiles.map((value) => value.connectionId)).toEqual([
        "bearer:paired",
        "bearer:other",
      ]);
      expect(document.credentials).toHaveLength(2);
      expect(memory.deleted).toEqual([]);
    }),
  );
});
