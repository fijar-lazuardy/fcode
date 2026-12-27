import { useGT } from "gt-react-native";
import { isManagedSettingPath, type ServerProvider } from "@t3tools/contracts";
import { View } from "react-native";

import { AppText as Text } from "../../components/ui/AppText";
import { useProviderInstanceMutation } from "./ClaudeAccounts";
import { SettingsSwitchRow } from "./components/SettingsSwitchRow";
import type { SettingsTarget } from "./settings-environment-filter";

/** Opt-in for reading limits with the account's Google sign-in. */
export function AntigravityUsageLimits({
  environment,
  provider,
}: {
  readonly environment: SettingsTarget;
  readonly provider: ServerProvider;
}) {
  const gt = useGT();
  const { run, pending, error } = useProviderInstanceMutation(environment, "Antigravity");
  const { instanceId, driver } = provider;
  const instance = environment.serverConfig.settings.providerInstances[instanceId] ?? { driver };
  const config = (instance.config ?? {}) as Record<string, unknown>;
  const policy = environment.serverConfig.managedPolicy;
  const locked =
    isManagedSettingPath(policy, `providerInstances.${instanceId}`) ||
    Boolean(
      policy?.limits?.providers?.lockedInstanceFields?.[driver]?.includes("config.showUsageLimits"),
    );
  function toggle(on: boolean) {
    const { showUsageLimits: _showUsageLimits, ...rest } = config;
    void run({
      operation: "upsert",
      instanceId,
      instance: { ...instance, config: on ? { ...rest, showUsageLimits: true } : rest },
    });
  }
  return (
    <View>
      <SettingsSwitchRow
        label={gt("Show usage limits")}
        subtitle={gt(
          "Uses your Google sign-in outside Google's own app, which may break Google's terms and could get your Antigravity access suspended.",
        )}
        value={config.showUsageLimits === true}
        disabled={pending || locked}
        onValueChange={toggle}
      />
      {locked && policy ? (
        <Text className="px-4 pb-3 text-sm text-foreground-muted">
          {gt("Managed by {organization}.", { organization: policy.organization })}
        </Text>
      ) : null}
      {error ? (
        <Text accessibilityRole="alert" className="px-4 pb-3 text-danger-foreground">
          {error}
        </Text>
      ) : null}
    </View>
  );
}
