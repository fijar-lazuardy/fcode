import { useNavigation } from "@react-navigation/native";
import { newAgentTeam, sortAgentTeams } from "@t3tools/client-runtime/state/agent-teams";
import { AgentTeamId } from "@t3tools/contracts";
import { T, useGT, useMessages } from "gt-react-native";
import { View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { AppText as Text } from "../../components/ui/AppText";
import * as Dialog from "../../components/ui/Dialog";
import { ListActionRow } from "../../components/ui/ListActionRow";
import { ListRow } from "../../components/ui/ListRow";
import { ScreenScrollView } from "../../components/ui/ScreenScrollView";
import { agentTeamSummary } from "../../lib/agentTeams";
import { uuidv4 } from "../../lib/uuid";
import { writeTeamSettings } from "../../state/agent-team-writer";
import { addTeam, newTeamLead } from "./agentTeamSettings";
import { useSettingsEnvironmentMenu } from "./components/SettingsEnvironmentFilterHeader";
import { SettingsScreen } from "./components/SettingsScreen";
import { SettingsSection } from "./components/SettingsSection";
import { useSettingsEnvironmentFilter, type SettingsTarget } from "./settings-environment-filter";
import { useTeamServer, useTeamServerEnvironments } from "./useTeamServer";

export function SettingsTeamsRouteScreen() {
  const gt = useGT();
  const insets = useSafeAreaInsets();
  const environmentMenu = useSettingsEnvironmentMenu();
  const { selectedIds } = useSettingsEnvironmentFilter();
  const environments = useTeamServerEnvironments().filter(
    (entry) => selectedIds === null || selectedIds.has(entry.environmentId),
  );
  return (
    <SettingsScreen title={gt("Teams", { $context: "agent teams" })} menus={[environmentMenu]}>
      <ScreenScrollView
        className="flex-1"
        contentInsetAdjustmentBehavior="automatic"
        contentContainerClassName="gap-6 px-5 pt-4"
        contentContainerStyle={{ paddingBottom: Math.max(insets.bottom, 18) + 18 }}
      >
        <Text className="px-2 text-sm text-foreground-muted">
          <T>A team is a lead, which you talk to, and the models it hands work to.</T>
        </Text>
        {environments.length === 0 ? (
          <Text className="px-2 text-base text-foreground-muted">
            <T>Select a connected environment.</T>
          </Text>
        ) : (
          environments.map((environment) => (
            <ServerTeams key={environment.environmentId} environment={environment} />
          ))
        )}
      </ScreenScrollView>
    </SettingsScreen>
  );
}

function Note({ children }: { readonly children: string }) {
  return <Text className="p-4 text-sm text-foreground-muted">{children}</Text>;
}

function ServerTeams({ environment }: { readonly environment: SettingsTarget }) {
  const gt = useGT();
  const m = useMessages();
  const navigation = useNavigation();
  const server = useTeamServer(environment);
  if (server === null) return null;
  const { environmentId, config } = server;
  if (!server.supported) {
    return (
      <SettingsSection title={server.label}>
        <Note>{gt("This server doesn't know teams yet. Update it to use them.")}</Note>
      </SettingsSection>
    );
  }
  const teams = sortAgentTeams(config.settings.agentTeams);
  const lead = newTeamLead(config);
  const open = (teamId: string) => navigation.navigate("SettingsTeam", { environmentId, teamId });
  const add = async () => {
    if (lead === null) return;
    const id = AgentTeamId.make(uuidv4());
    const result = await writeTeamSettings(environmentId, addTeam(id, newAgentTeam(lead, m)));
    if (result.status === "saved") open(id);
    else if (result.status === "refused") {
      Dialog.alert(gt("Could not save settings"), result.error);
    }
  };
  return (
    <SettingsSection title={server.label} footer={server.readOnlyReason ?? undefined}>
      {teams.length === 0 ? (
        <Note>{gt("No teams. Threads use one model for everything.")}</Note>
      ) : null}
      {teams.map(({ id, team }, index) => (
        <View key={id} className={index > 0 ? "border-t border-border-subtle" : undefined}>
          <ListRow
            label={team.name}
            description={agentTeamSummary(team, config, m)}
            detail={
              config.settings.defaultAgentTeamId === id
                ? gt("Default", { $context: "team new threads use" })
                : undefined
            }
            onPress={() => open(id)}
          />
        </View>
      ))}
      {server.readOnlyReason === null ? (
        <View className="border-t border-border-subtle">
          <ListActionRow
            icon="plus"
            label={gt("Add team")}
            description={lead === null ? gt("Sign in to a provider first.") : undefined}
            disabled={lead === null}
            loading={server.pending}
            onPress={() => void add()}
          />
        </View>
      ) : null}
    </SettingsSection>
  );
}
