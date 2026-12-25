import { T, useGT } from "gt-react-native";
import type { EnvironmentId } from "@t3tools/contracts";
import { AsyncResult } from "effect/reactivity";
import { useEffect, useState } from "react";
import { View } from "react-native";

import { AppText as Text } from "../../components/ui/AppText";
import { describeOutdatedServer } from "../../state/server";
import { useAtomCommand } from "../../state/use-atom-command";
import { SettingsSection } from "./components/SettingsSection";

export function OutdatedServerUpdateSection({
  environmentId,
}: {
  readonly environmentId: EnvironmentId;
}) {
  const gt = useGT();
  const describe = useAtomCommand(describeOutdatedServer, { reportFailure: false });
  const [version, setVersion] = useState<string | null>(null);

  // oxlint-disable-next-line t3code/no-unreasoned-state-sync -- an outdated server sends no config, so its version must be fetched
  useEffect(() => {
    let current = true;
    void describe(environmentId).then((result) => {
      if (current && AsyncResult.isSuccess(result)) setVersion(result.value.serverVersion);
    });
    return () => {
      current = false;
    };
  }, [describe, environmentId]);

  return (
    <SettingsSection title="T3 Code">
      <View className="gap-1 p-4">
        <Text className="text-base text-foreground">
          {version ? gt("Version {version}", { version }) : gt("Update required")}
        </Text>
        <Text className="text-sm text-foreground-muted">
          <T>This app needs a newer server. Update fcode on that machine.</T>
        </Text>
      </View>
    </SettingsSection>
  );
}
