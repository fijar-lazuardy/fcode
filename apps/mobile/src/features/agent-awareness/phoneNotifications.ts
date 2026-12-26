import { connectionRoutes, routeHttpBaseUrl } from "@t3tools/client-runtime/connection";
import { errorDisplayMessage } from "@t3tools/client-runtime/errors";
import { createPhoneNotificationEnvironmentAtoms } from "@t3tools/client-runtime/state/phoneNotifications";
import { runAtomCommand } from "@t3tools/client-runtime/state/runtime";
import type { EnvironmentId, PhoneNotificationKinds } from "@t3tools/contracts";
import * as Cause from "effect/Cause";
import * as Effect from "effect/Effect";
import * as Option from "effect/Option";
import { AsyncResult, Atom } from "effect/reactivity";
import * as Notifications from "expo-notifications";
import { msg } from "gt-react-native";
import { AppState, Platform } from "react-native";

import { environmentCatalog } from "../../connection/catalog";
import { connectionAtomRuntime } from "../../connection/runtime";
import { m } from "../../i18n/messages";
import { appAtomRegistry } from "../../state/atom-registry";
import { mobilePreferencesAtom, saveMobilePreferences } from "../../state/preferences";
import { environmentPresentations } from "../../state/presentation";
import { environmentSession } from "../../state/session";
import {
  androidPhoneNotificationKey,
  appScheme,
  configureAndroidPhoneNotifications,
  isAndroidFirebaseAvailable,
  keepAndroidPhoneNotificationKeys,
} from "./androidNotifications";
import { requestAgentNotificationPermission } from "./notificationPermissions";
import {
  answerAddresses,
  createPhoneNotificationSync,
  DEFAULT_PHONE_NOTIFICATION_PREFERENCES,
  type NativePhoneNotificationState,
  type PhoneNotificationServer,
} from "./phoneNotificationSync";
import type { PhoneNotificationPreferences } from "../../persistence/mobile-preferences";

export const phoneNotificationEnvironment =
  createPhoneNotificationEnvironmentAtoms(connectionAtomRuntime);

/** Why Firebase would not give this phone a token, until it does. */
export const phoneNotificationTokenErrorAtom = Atom.make<string | null>(null).pipe(
  Atom.keepAlive,
  Atom.withLabel("mobile:phone-notifications:token-error"),
);

// Strings, so a watcher wakes only when something it reads changes.
const preferencesKeyAtom = Atom.make((get) => {
  const preferences = get(mobilePreferencesAtom);
  return AsyncResult.isSuccess(preferences)
    ? JSON.stringify(preferences.value.phoneNotifications ?? DEFAULT_PHONE_NOTIFICATION_PREFERENCES)
    : null;
}).pipe(Atom.withLabel("mobile:phone-notifications:preferences"));

const serversKeyAtom = Atom.make((get) => {
  const catalog = get(environmentCatalog.catalogValueAtom);
  if (!catalog.isReady) return null;
  return JSON.stringify(
    [...catalog.entries].map(([environmentId, entry]): PhoneNotificationServer => {
      const presentation = get(environmentPresentations.presentationAtom(environmentId));
      const inUse = Option.getOrNull(
        get(environmentSession.preparedConnectionValueAtom(environmentId)),
      );
      return {
        environmentId,
        addresses: answerAddresses([
          inUse?.httpBaseUrl ?? null,
          ...connectionRoutes(entry).map(routeHttpBaseUrl),
        ]),
        label: entry.target.label,
        enabled: entry.enabled,
        connected: presentation?.connection.phase === "connected",
        supported: presentation?.serverConfig?.environment.capabilities.phoneNotifications === true,
      };
    }),
  );
}).pipe(Atom.withLabel("mobile:phone-notifications:servers"));

function read<A>(atom: Atom.Atom<string | null>): A | null {
  const value = appAtomRegistry.get(atom);
  return value === null ? null : (JSON.parse(value) as A);
}

let configured: string | null = null;

function configureNative(state: NativePhoneNotificationState): void {
  const next = JSON.stringify({
    ...state,
    scheme: appScheme(),
    texts: {
      approval: m(msg("An agent needs your approval")),
      question: m(msg("An agent has a question for you")),
      finished: m(msg("An agent finished")),
      failed: m(msg("An agent run failed")),
      test: m(msg("Test notification")),
    },
    detailTexts: {
      approval: m(msg("Needs your approval")),
      question: m(msg("Has a question")),
      finished: m(msg("Finished", { $context: "kind of notification" })),
      failed: m(msg("Failed", { $context: "kind of notification" })),
      shortened: m(msg("Shortened here. Open the thread to read all of it.")),
    },
    answerTexts: {
      allow: m(msg("Allow once")),
      decline: m(msg("Decline", { $context: "verb, rejects the approval request" })),
      sending: m(msg("Sending… If this stays, open the thread.")),
      allowed: m(msg("Allowed")),
      declined: m(msg("Declined", { $context: "the approval request was rejected" })),
      already_answered: m(msg("This was already answered.")),
      expired: m(msg("This request has expired.")),
      changed: m(msg("The request changed. Open the thread to answer it.")),
      not_allowed: m(msg("This phone can't answer this. Open the thread.")),
      failed: m(msg("Nothing was answered. Try again or open the thread.")),
      unreachable: m(msg("Couldn't reach the server. Check your connection and try again.")),
      unconfirmed: m(msg("Couldn't confirm your answer arrived. Open the thread to check.")),
      locked: m(msg("Unlock your phone, then press again.")),
    },
    channels: {
      needsYou: m(msg("Needs you", { $context: "kind of notification" })),
      finished: m(msg("Finished", { $context: "kind of notification" })),
      failed: m(msg("Failed", { $context: "kind of notification" })),
    },
  });
  if (next === configured) return;
  configureAndroidPhoneNotifications(next);
  configured = next;
}

const environmentIdOf = (environmentId: string) => environmentId as EnvironmentId;

const sync = createPhoneNotificationSync({
  preferences: () => read<PhoneNotificationPreferences>(preferencesKeyAtom),
  servers: () => read<ReadonlyArray<PhoneNotificationServer>>(serversKeyAtom),
  savePreferences: async (change) => {
    await runAtomCommand(appAtomRegistry, saveMobilePreferences, {
      transform: (current) => ({
        phoneNotifications: change(
          current.phoneNotifications ?? DEFAULT_PHONE_NOTIFICATION_PREFERENCES,
        ),
      }),
    });
  },
  allowed: async () =>
    isAndroidFirebaseAvailable() &&
    (await Notifications.getPermissionsAsync().then(
      (permission) => permission.granted,
      () => false,
    )),
  getToken: async () => {
    const token = await Notifications.getDevicePushTokenAsync();
    appAtomRegistry.set(phoneNotificationTokenErrorAtom, null);
    return String(token.data);
  },
  deleteToken: () => Notifications.unregisterForNotificationsAsync(),
  tokenFailed: (error) => {
    appAtomRegistry.set(
      phoneNotificationTokenErrorAtom,
      error instanceof Error ? error.message : String(error),
    );
  },
  register: async (environmentId, input) => {
    const result = await runAtomCommand(
      appAtomRegistry,
      phoneNotificationEnvironment.register,
      { environmentId: environmentIdOf(environmentId), input },
      { reportFailure: false },
    );
    return AsyncResult.isSuccess(result);
  },
  unregister: async (environmentId) => {
    const result = await runAtomCommand(
      appAtomRegistry,
      phoneNotificationEnvironment.unregister,
      { environmentId: environmentIdOf(environmentId), input: {} },
      { reportFailure: false },
    );
    return AsyncResult.isSuccess(result);
  },
  configureNative,
  key: androidPhoneNotificationKey,
  keepKeys: keepAndroidPhoneNotificationKeys,
});

/** App-lifetime: follows choices, servers, the token and Android's permission. */
export function installPhoneNotifications(): () => void {
  if (Platform.OS !== "android") return () => {};
  const changed = () => void sync.sync();
  const unsubscribes = [
    appAtomRegistry.subscribe(preferencesKeyAtom, changed, { immediate: true }),
    appAtomRegistry.subscribe(serversKeyAtom, changed, { immediate: true }),
  ];
  // Android's permission can change while the app is in the background.
  const appState = AppState.addEventListener("change", (state) => {
    if (state === "active") void sync.retry();
  });
  const tokens = Notifications.addPushTokenListener((token) =>
    sync.tokenChanged(String(token.data)),
  );
  return () => {
    for (const unsubscribe of unsubscribes) unsubscribe();
    appState.remove();
    tokens.remove();
  };
}

/** The notification texts are kept natively, so a language switch hands them over again. */
export function refreshPhoneNotifications(): void {
  if (Platform.OS === "android") void sync.sync();
}

const savePreferencePatch = (patch: Partial<PhoneNotificationPreferences>) =>
  runAtomCommand(appAtomRegistry, saveMobilePreferences, {
    transform: (current) => ({
      phoneNotifications: {
        ...(current.phoneNotifications ?? DEFAULT_PHONE_NOTIFICATION_PREFERENCES),
        ...patch,
      },
    }),
  });

/** Turning on asks for Android's permission first; nothing is stored if the user says no. */
export async function setPhoneNotificationsEnabled(enabled: boolean): Promise<"saved" | "denied"> {
  if (enabled) {
    const permission = await Effect.runPromise(requestAgentNotificationPermission);
    if (permission.type !== "granted") return "denied";
  }
  await savePreferencePatch({ enabled });
  // Not awaited: a slow server must not hold up what the page shows.
  void sync.retry();
  return "saved";
}

export function setPhoneNotificationKind(kind: keyof PhoneNotificationKinds, value: boolean): void {
  void savePreferencePatch({ [kind]: value });
}

export function readPhoneNotificationStatus(environmentId: EnvironmentId) {
  return runAtomCommand(
    appAtomRegistry,
    phoneNotificationEnvironment.getStatus,
    { environmentId, input: {} },
    { reportFailure: false },
  );
}

/** Returns the reason the test was not sent, or null once Google accepted it. */
export async function sendTestPhoneNotification(
  environmentId: EnvironmentId,
): Promise<string | null> {
  const result = await runAtomCommand(
    appAtomRegistry,
    phoneNotificationEnvironment.sendTest,
    { environmentId, input: {} },
    { reportFailure: false },
  );
  if (AsyncResult.isSuccess(result)) return null;
  const error = Cause.squash(result.cause);
  if (
    typeof error === "object" &&
    error !== null &&
    "_tag" in error &&
    error._tag === "PhoneNotificationTestError" &&
    "reason" in error
  ) {
    const code = "code" in error && typeof error.code === "string" ? ` (${error.code})` : "";
    switch (error.reason) {
      case "no_key":
        return m(msg("This server has no Firebase key."));
      case "invalid_key":
        return m(msg("The server's Firebase key can't be read. Set it again.")) + code;
      case "not_registered":
        void sync.registerAgain(environmentId);
        return m(msg("The server didn't have this phone. Try again."));
      case "token_gone":
        void sync.renewToken();
        return m(msg("Google no longer accepted this phone's token. Try again.")) + code;
      case "wrong_project":
        return m(msg("The app and the server's key are from different Firebase projects.")) + code;
      case "denied":
        return m(msg("Google refused the server's key. Check its permissions in Firebase.")) + code;
      case "unreachable":
        return m(msg("The server couldn't reach Google.")) + code;
      case "rejected":
        return m(msg("Google rejected the notification.")) + code;
    }
  }
  return errorDisplayMessage(error, m) ?? m(msg("The test notification was not sent."));
}

export function removeEnvironmentWithPhoneNotifications<A>(
  environmentId: EnvironmentId,
  remove: () => Promise<A>,
): Promise<A> {
  return Platform.OS === "android" ? sync.removeServer(environmentId, remove) : remove();
}
