import { useAtomValue } from "@effect/atom-react";
import { useFocusEffect } from "@react-navigation/native";
import { AuthOrchestrationReadScope } from "@t3tools/contracts";
import { AsyncResult } from "effect/reactivity";
import * as Notifications from "expo-notifications";
import { T, useGT } from "gt-react-native";
import { useCallback, useState } from "react";
import { AppState, Linking, Platform, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { AppText as Text } from "../../components/ui/AppText";
import * as Dialog from "../../components/ui/Dialog";
import { ListActionRow } from "../../components/ui/ListActionRow";
import { ScreenScrollView } from "../../components/ui/ScreenScrollView";
import { useEnvironments, type EnvironmentPresentation } from "../../state/environments";
import { mobilePreferencesAtom } from "../../state/preferences";
import { formatEnvironmentQueryError } from "../../state/query";
import { useEnvironmentScopeDenied } from "../../state/session";
import { isAndroidFirebaseAvailable } from "../agent-awareness/androidNotifications";
import {
  phoneNotificationEnvironment,
  phoneNotificationTokenErrorAtom,
  readPhoneNotificationStatus,
  sendTestPhoneNotification,
  setPhoneNotificationKind,
  setPhoneNotificationsEnabled,
} from "../agent-awareness/phoneNotifications";
import { DEFAULT_PHONE_NOTIFICATION_PREFERENCES } from "../agent-awareness/phoneNotificationSync";
import { useSettingsEnvironmentMenu } from "./components/SettingsEnvironmentFilterHeader";
import { SettingsScreen } from "./components/SettingsScreen";
import { SettingsSection } from "./components/SettingsSection";
import { SettingsSwitchRow } from "./components/SettingsSwitchRow";
import { useSettingsEnvironmentFilter } from "./settings-environment-filter";

export function SettingsNotificationsRouteScreen() {
  const gt = useGT();
  const insets = useSafeAreaInsets();
  const environmentMenu = useSettingsEnvironmentMenu();
  return (
    <SettingsScreen title={gt("Notifications")} menus={[environmentMenu]}>
      <ScreenScrollView
        className="flex-1"
        contentInsetAdjustmentBehavior="automatic"
        contentContainerClassName="gap-6 px-5 pt-4"
        contentContainerStyle={{ paddingBottom: Math.max(insets.bottom, 18) + 18 }}
      >
        {Platform.OS === "android" ? (
          <AndroidNotificationSettings />
        ) : (
          <Text className="px-2 text-base text-foreground-muted">
            <T>Notifications are only available on Android for now.</T>
          </Text>
        )}
      </ScreenScrollView>
    </SettingsScreen>
  );
}

/** Calls `onReturn` when the page comes into view, also from Android's settings or another app. */
function useOnReturn(onReturn: () => void) {
  useFocusEffect(
    useCallback(() => {
      onReturn();
      const subscription = AppState.addEventListener("change", (state) => {
        if (state === "active") onReturn();
      });
      return () => subscription.remove();
    }, [onReturn]),
  );
}

function Note({ children }: { readonly children: string }) {
  return <Text className="p-4 text-sm text-foreground-muted">{children}</Text>;
}

function AndroidNotificationSettings() {
  const gt = useGT();
  const stored = useAtomValue(mobilePreferencesAtom);
  const tokenError = useAtomValue(phoneNotificationTokenErrorAtom);
  const { selectedIds } = useSettingsEnvironmentFilter();
  const environments = useEnvironments().environments.filter(
    (entry) => selectedIds === null || selectedIds.has(entry.environmentId),
  );
  const [permitted, setPermitted] = useState<boolean | null>(null);
  const [refused, setRefused] = useState(false);
  useOnReturn(
    useCallback(() => {
      void Notifications.getPermissionsAsync().then((permission) => {
        setPermitted(permission.granted);
        if (permission.granted) setRefused(false);
      });
    }, []),
  );

  const loaded = AsyncResult.isSuccess(stored);
  const preferences =
    (loaded ? stored.value.phoneNotifications : undefined) ??
    DEFAULT_PHONE_NOTIFICATION_PREFERENCES;
  const built = isAndroidFirebaseAvailable();
  const blocked = permitted === false && (preferences.enabled || refused);
  const setEnabled = async (enabled: boolean) => {
    try {
      const result = await setPhoneNotificationsEnabled(enabled);
      setRefused(result === "denied");
      setPermitted(result !== "denied");
    } catch (error) {
      Dialog.alert(
        gt("Could not change notifications"),
        error instanceof Error ? error.message : String(error),
      );
    }
  };
  const kinds = [
    [
      "needsYou",
      gt("Needs you", { $context: "kind of notification" }),
      gt("An agent asks for approval or has a question."),
    ],
    [
      "finished",
      gt("Finished", { $context: "kind of notification" }),
      gt("A thread finishes its work."),
    ],
    ["failed", gt("Failed", { $context: "kind of notification" }), gt("A thread's run fails.")],
  ] as const;

  return (
    <>
      <SettingsSection
        footer={
          tokenError === null
            ? gt(
                "Sent by your own server through Firebase. Google can't read thread names or requests.",
              )
            : gt("Firebase didn't give this phone a token: {reason}", { reason: tokenError })
        }
      >
        <SettingsSwitchRow
          icon="bell.badge"
          label={gt("Notifications")}
          disabled={!loaded || (!built && !preferences.enabled)}
          value={preferences.enabled}
          onValueChange={(enabled) => void setEnabled(enabled)}
        />
        {!built ? (
          <Note>
            {gt(
              "This build has no Firebase file, so it can't get notifications. Add google-services.json and build the app again.",
            )}
          </Note>
        ) : null}
        {blocked ? (
          <View className="border-t border-border-subtle">
            <Note>{gt("Android is blocking notifications from this app.")}</Note>
            <ListActionRow
              icon="gearshape"
              label={gt("Open Android settings")}
              onPress={() => void Linking.openSettings()}
            />
          </View>
        ) : null}
      </SettingsSection>
      <SettingsSection title={gt("Notify me when")}>
        {kinds.map(([kind, label, description], index) => (
          <View key={kind} className={index > 0 ? "border-t border-border-subtle" : undefined}>
            <SettingsSwitchRow
              label={label}
              subtitle={description}
              disabled={!preferences.enabled}
              value={preferences[kind]}
              onValueChange={(value) => setPhoneNotificationKind(kind, value)}
            />
          </View>
        ))}
      </SettingsSection>
      {environments.map((environment) => (
        <ServerNotifications
          key={environment.environmentId}
          environment={environment}
          sending={preferences.enabled && built && permitted === true}
        />
      ))}
    </>
  );
}

function ServerNotifications({
  environment,
  sending,
}: {
  readonly environment: EnvironmentPresentation;
  /** Whether this phone is set to receive, so a test has somewhere to go. */
  readonly sending: boolean;
}) {
  const gt = useGT();
  const { environmentId, label, serverConfig } = environment;
  const connected = environment.connection.phase === "connected";
  const supported = serverConfig?.environment.capabilities.phoneNotifications === true;
  const denied = useEnvironmentScopeDenied(environmentId, AuthOrchestrationReadScope);
  const permitted = useAtomValue(
    phoneNotificationEnvironment.sendTest.permissionAtom(environmentId),
  );
  const [status, setStatus] = useState<Awaited<
    ReturnType<typeof readPhoneNotificationStatus>
  > | null>(null);
  const askable = connected && supported && !denied;
  // The key is set from the server's shell, so ask again each time the page is returned to.
  useOnReturn(
    useCallback(() => {
      if (askable) void readPhoneNotificationStatus(environmentId).then(setStatus);
    }, [askable, environmentId]),
  );
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<string | null>(null);
  const keyConfigured =
    status !== null && AsyncResult.isSuccess(status) ? status.value.keyConfigured : null;
  const ready = askable && keyConfigured === true;

  const line = !connected
    ? gt("Offline", { $context: "server not connected" })
    : !supported
      ? gt("Update this server to get notifications.")
      : denied
        ? gt("This phone isn't allowed to use this server's notifications.")
        : status === null
          ? gt("Checking…")
          : AsyncResult.isFailure(status)
            ? formatEnvironmentQueryError(status.cause)
            : !keyConfigured
              ? gt("No Firebase key on this server. Run {command} on it.", {
                  command: "fcode notifications set-key <file>",
                })
              : gt("Ready", { $context: "server can send notifications" });

  const test = async () => {
    setTesting(true);
    setResult(null);
    const failure = await sendTestPhoneNotification(environmentId);
    setResult(failure ?? gt("Sent. It should arrive in a few seconds."));
    setTesting(false);
  };

  return (
    <SettingsSection title={label} footer={result ?? undefined}>
      <Note>{line}</Note>
      {ready ? (
        <View className="border-t border-border-subtle">
          <ListActionRow
            icon="arrow.up.circle"
            label={gt("Send test")}
            description={sending ? undefined : gt("Turn notifications on first.")}
            disabled={!sending || !permitted}
            loading={testing}
            onPress={() => void test()}
          />
        </View>
      ) : null}
    </SettingsSection>
  );
}
