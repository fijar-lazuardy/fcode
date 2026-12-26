import type { PhoneNotificationKinds } from "@t3tools/contracts";

import { coalescedRun } from "../../lib/coalescedRun";
import type { PhoneNotificationPreferences } from "../../persistence/mobile-preferences";

export const DEFAULT_PHONE_NOTIFICATION_PREFERENCES: PhoneNotificationPreferences = {
  enabled: false,
  needsYou: true,
  finished: true,
  failed: true,
  servers: [],
  hasToken: false,
};

export interface PhoneNotificationServer {
  readonly environmentId: string;
  readonly label: string;
  /** Not switched off on this phone. */
  readonly enabled: boolean;
  readonly connected: boolean;
  readonly supported: boolean;
  /** HTTP base addresses that reach it, the one in use first. */
  readonly addresses: ReadonlyArray<string>;
}

export interface NativePhoneNotificationState {
  readonly enabled: boolean;
  readonly kinds: PhoneNotificationKinds;
  /** Every server that may notify, with the name to show for it, or "" to show none. */
  readonly environments: Readonly<Record<string, string>>;
  /** Where each of them takes an answer given from a notification. */
  readonly addresses: Readonly<Record<string, ReadonlyArray<string>>>;
}

export interface PhoneNotificationSyncDeps {
  /** Null until the stored choices are read. */
  readonly preferences: () => PhoneNotificationPreferences | null;
  /** Null until the saved servers are read. */
  readonly servers: () => ReadonlyArray<PhoneNotificationServer> | null;
  readonly savePreferences: (
    change: (current: PhoneNotificationPreferences) => PhoneNotificationPreferences,
  ) => Promise<void>;
  /** Whether this build can receive notifications and Android lets it post them. */
  readonly allowed: () => Promise<boolean>;
  readonly getToken: () => Promise<string>;
  readonly deleteToken: () => Promise<void>;
  readonly tokenFailed: (error: unknown) => void;
  /** Both resolve false when the server did not accept the call. */
  readonly register: (
    environmentId: string,
    input: {
      readonly token: string;
      readonly kinds: PhoneNotificationKinds;
      readonly key?: string;
    },
  ) => Promise<boolean>;
  readonly unregister: (environmentId: string) => Promise<boolean>;
  readonly configureNative: (state: NativePhoneNotificationState) => void;
  /** The key the server seals alert text with, or null when the phone cannot keep one. */
  readonly key: (environmentId: string) => string | null;
  /** Deletes the keys of all other servers. */
  readonly keepKeys: (environmentIds: ReadonlyArray<string>) => void;
}

/** The http(s) addresses among these, each once, in the order given. */
export function answerAddresses(addresses: ReadonlyArray<string | null>): string[] {
  return [
    ...new Set(
      addresses.flatMap((address) =>
        address !== null && /^https?:\/\//i.test(address)
          ? [address.replace(/^https?/i, (scheme) => scheme.toLowerCase()).replace(/\/+$/, "")]
          : [],
      ),
    ),
  ];
}

const REMOVAL_WAIT_MS = 3_000;

const kindsOf = ({ needsYou, finished, failed }: PhoneNotificationPreferences) => ({
  needsYou,
  finished,
  failed,
});

/**
 * Keeps the servers' registrations in step with the phone's choices. It runs when something
 * changes and calls a server only when what that server holds would differ.
 */
export function createPhoneNotificationSync(deps: PhoneNotificationSyncDeps) {
  let token: string | null = null;
  let tokenDeleteFailed = false;
  let renewing = false;
  /** What each connected server was last asked to hold. */
  const asked = new Map<string, { readonly key: string; ok: boolean }>();
  const removing = new Set<string>();

  const save = async (
    change: (current: PhoneNotificationPreferences) => PhoneNotificationPreferences,
  ) => {
    const current = deps.preferences();
    // Saving an unchanged value would still wake the watcher that called us.
    if (current === null || JSON.stringify(change(current)) === JSON.stringify(current)) return;
    await deps.savePreferences(change);
  };
  const forgetRegistration = (environmentId: string) =>
    save((current) => ({
      ...current,
      servers: current.servers.filter((id) => id !== environmentId),
    }));

  const register = async (environmentId: string) => {
    if (token === null) {
      // Recorded first: a token Firebase issued must be deleted even if we never hear of it.
      await save((current) => ({ ...current, hasToken: true }));
      try {
        token = await deps.getToken();
      } catch (error) {
        deps.tokenFailed(error);
        return;
      }
    }
    const preferences = deps.preferences();
    if (preferences === null || !preferences.enabled) return;
    const kinds = kindsOf(preferences);
    const sealKey = deps.key(environmentId);
    const key = JSON.stringify([token, kinds, sealKey]);
    if (asked.get(environmentId)?.key === key) return;
    const request = { key, ok: false };
    asked.set(environmentId, request);
    await save((current) => ({
      ...current,
      servers: current.servers.includes(environmentId)
        ? current.servers
        : [...current.servers, environmentId],
    }));
    request.ok = await deps.register(environmentId, {
      token,
      kinds,
      ...(sealKey === null ? {} : { key: sealKey }),
    });
  };

  const unregister = async (environmentId: string) => {
    if (!deps.preferences()?.servers.includes(environmentId)) return;
    if (asked.get(environmentId)?.key === "off") return;
    const request = { key: "off", ok: false };
    asked.set(environmentId, request);
    request.ok = await deps.unregister(environmentId);
    if (request.ok) await forgetRegistration(environmentId);
  };

  const run = coalescedRun(async () => {
    const preferences = deps.preferences();
    const servers = deps.servers();
    if (preferences === null || servers === null) return;
    const paired = new Set(servers.map((server) => server.environmentId));
    await save((current) => ({
      ...current,
      servers: current.servers.filter((id) => paired.has(id)),
    }));
    if (renewing) {
      renewing = false;
      await deps.deleteToken().catch(() => undefined);
      token = null;
      asked.clear();
    }
    const active = preferences.enabled && (await deps.allowed());
    for (const server of servers) {
      const { environmentId } = server;
      if (!server.connected || !server.supported || removing.has(environmentId)) continue;
      if (!active || !deps.preferences()?.enabled) await unregister(environmentId);
      else if (server.enabled) await register(environmentId);
    }
    const latest = deps.preferences();
    if (latest !== null && !latest.enabled && latest.hasToken && !tokenDeleteFailed) {
      try {
        await deps.deleteToken();
        token = null;
        await save((current) => ({ ...current, hasToken: false }));
      } catch {
        tokenDeleteFailed = true;
      }
    }
  });

  const sync = (): Promise<void> => {
    const preferences = deps.preferences();
    const servers = deps.servers();
    if (preferences !== null && servers !== null) {
      // Ahead of any request, so turning off takes effect with every server unreachable.
      deps.configureNative({
        enabled: preferences.enabled,
        kinds: kindsOf(preferences),
        environments: Object.fromEntries(
          servers
            .filter((server) => server.enabled)
            .map((server) => [server.environmentId, servers.length > 1 ? server.label : ""]),
        ),
        addresses: Object.fromEntries(
          servers
            .filter((server) => server.enabled)
            .map((server) => [server.environmentId, server.addresses]),
        ),
      });
      deps.keepKeys(preferences.enabled ? servers.map((server) => server.environmentId) : []);
      if (preferences.enabled) tokenDeleteFailed = false;
      // A dropped server is asked again when it returns.
      for (const server of servers) {
        if (!server.connected) asked.delete(server.environmentId);
      }
    }
    return run();
  };

  return {
    sync,
    /** Asks again for what failed, such as after the app comes back to the front. */
    retry: (): Promise<void> => {
      tokenDeleteFailed = false;
      for (const [environmentId, request] of asked) {
        if (!request.ok) asked.delete(environmentId);
      }
      return sync();
    },
    tokenChanged: (next: string): void => {
      if (next === token) return;
      if (!deps.preferences()?.enabled) {
        // Possibly one already deleted, so turning on asks Firebase again.
        token = null;
        return;
      }
      token = next;
      void sync();
    },
    /** For a token Google no longer accepts. */
    renewToken: (): Promise<void> => {
      // Done inside the run, so no registration under way can use the token being deleted.
      renewing = true;
      return sync();
    },
    /** Registers with one server again, for one that lost this phone's registration. */
    registerAgain: (environmentId: string): Promise<void> => {
      asked.delete(environmentId);
      return sync();
    },
    /**
     * Unregisters from a server while it can still be reached, then removes it. The token stays:
     * the app has one for all its servers.
     */
    removeServer: async <A>(environmentId: string, remove: () => Promise<A>): Promise<A> => {
      removing.add(environmentId);
      try {
        const connected = deps
          .servers()
          ?.some((server) => server.environmentId === environmentId && server.connected);
        if (connected && deps.preferences()?.servers.includes(environmentId)) {
          let timer: ReturnType<typeof setTimeout> | undefined;
          // A server that stops answering must not keep the user from removing it.
          await Promise.race([
            run().then(() => deps.unregister(environmentId)),
            new Promise<void>((resolve) => {
              timer = setTimeout(resolve, REMOVAL_WAIT_MS);
            }),
          ]).catch(() => undefined);
          clearTimeout(timer);
        }
        return await remove();
      } finally {
        removing.delete(environmentId);
        asked.delete(environmentId);
        void sync();
      }
    },
  };
}
