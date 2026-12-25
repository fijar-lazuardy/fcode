import {
  StackActions,
  useFocusEffect,
  useNavigation,
  type StaticScreenProps,
} from "@react-navigation/native";
import {
  AGENT_TEAM_ROLES,
  agentTeamById,
  MAX_TEAM_INSTRUCTIONS_LENGTH,
  MAX_TEAM_NAME_LENGTH,
  setTeamRoleInstructions,
  setTeamRoleModel,
  teamRoleDescription,
  teamRoleName,
} from "@t3tools/client-runtime/state/agent-teams";
import {
  AgentTeamId,
  type AgentTeam,
  type AgentTeamRole,
  type EnvironmentId,
  type ModelSelection,
} from "@t3tools/contracts";
import { msg, T, useGT, useMessages } from "gt-react-native";
import { useEffect, useEffectEvent, useRef, useState } from "react";
import { Pressable, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { SymbolView } from "../../components/ui/AppSymbol";
import { AppText as Text, AppTextInput } from "../../components/ui/AppText";
import * as Dialog from "../../components/ui/Dialog";
import { ListActionRow } from "../../components/ui/ListActionRow";
import { ListChoiceRow } from "../../components/ui/ListChoiceRow";
import { ListRow } from "../../components/ui/ListRow";
import { Menu } from "../../components/ui/Menu";
import { ScreenScrollView } from "../../components/ui/ScreenScrollView";
import { buildModelOptions, groupByProvider } from "../../lib/modelOptions";
import { resolveProviderOptionDescriptors } from "../../lib/providerOptions";
import { uuidv4 } from "../../lib/uuid";
import { writeTeamSettings } from "../../state/agent-team-writer";
import { ThreadSettingsPickerScreen } from "../threads/ThreadSettingsSheet";
import {
  duplicateTeam,
  editTeam,
  readOnlyNotEnforced,
  removeTeam,
  teamModel,
  type TeamChange,
} from "./agentTeamSettings";
import { SettingsScreen } from "./components/SettingsScreen";
import { SettingsSection } from "./components/SettingsSection";
import { SettingsSwitchRow } from "./components/SettingsSwitchRow";
import type { SettingsTarget } from "./settings-environment-filter";
import { useTeamServer, useTeamServerEnvironments } from "./useTeamServer";

type TeamParams = { readonly environmentId: EnvironmentId; readonly teamId: string };
type TeamPart = "lead" | AgentTeamRole;

const FLOWS = [
  {
    flow: "auto",
    label: msg("Auto", { $context: "team flow" }),
    description: msg("The lead chooses the steps"),
  },
  {
    flow: "fixed",
    label: msg("Fixed", { $context: "team flow" }),
    description: msg("It follows them in order"),
  },
] as const;

const WORKER_COUNTS = [1, 2, 3, 4, 5, 6, 7, 8];
const FIX_ROUNDS = [0, 1, 2, 3, 4, 5];

const memberModel = (team: AgentTeam, part: TeamPart): ModelSelection | null =>
  part === "lead" ? team.lead : (team.roles[part]?.modelSelection ?? null);

const withModel = (team: AgentTeam, part: TeamPart, selection: ModelSelection): AgentTeam =>
  part === "lead" ? { ...team, lead: selection } : setTeamRoleModel(team, part, selection);

export function SettingsTeamRouteScreen({ route }: StaticScreenProps<TeamParams>) {
  const gt = useGT();
  const { environmentId, teamId } = route.params;
  const environment = useTeamServerEnvironments().find(
    (entry) => entry.environmentId === environmentId,
  );
  if (!environment) {
    return (
      <SettingsScreen title={gt("Team")}>
        <Text className="p-5 text-base text-foreground-muted">
          <T>Select a connected environment.</T>
        </Text>
      </SettingsScreen>
    );
  }
  return (
    <TeamEditor
      key={`${environmentId}:${teamId}`}
      environment={environment}
      teamId={AgentTeamId.make(teamId)}
    />
  );
}

function TeamEditor(props: { readonly environment: SettingsTarget; readonly teamId: AgentTeamId }) {
  const gt = useGT();
  const m = useMessages();
  const insets = useSafeAreaInsets();
  const navigation = useNavigation();
  const server = useTeamServer(props.environment);
  const { teamId } = props;
  const team = server ? agentTeamById(server.config.settings.agentTeams, teamId) : undefined;
  // Set once this screen has no team to show any more, so it says why at most once.
  const left = useRef(false);
  const gone = server !== null && team === undefined;
  useFocusEffect(() => {
    if (!gone || left.current) return;
    left.current = true;
    Dialog.alert(gt("This team was deleted."));
    navigation.goBack();
  });
  if (server === null || team === undefined) {
    return <SettingsScreen title={gt("Team")}>{null}</SettingsScreen>;
  }
  const { environmentId, config } = server;

  const readOnly = server.readOnlyReason !== null;
  const disabled = readOnly || server.pending;
  const save = async (change: TeamChange) => {
    const result = await writeTeamSettings(environmentId, change);
    if (result.status === "refused") {
      Dialog.alert(gt("Could not save settings"), result.error);
    }
    return result;
  };
  const edit = (change: (team: AgentTeam) => AgentTeam) => void save(editTeam(teamId, change));
  /** A text field's save: why it was refused, or null. */
  const saveText = async (change: (team: AgentTeam) => AgentTeam) => {
    const result = await writeTeamSettings(environmentId, editTeam(teamId, change));
    return result.status === "refused" ? result.error : null;
  };
  const duplicate = async () => {
    const newId = AgentTeamId.make(uuidv4());
    const result = await save(duplicateTeam(teamId, newId, m));
    if (result.status === "saved") {
      navigation.dispatch(StackActions.replace("SettingsTeam", { environmentId, teamId: newId }));
    }
  };
  const remove = () =>
    Dialog.confirm({
      title: gt("Delete team"),
      message: gt("Delete this team? Threads that use it go on with their own model."),
      cancelText: gt("Keep it"),
      confirmText: gt("Delete team"),
      destructive: true,
      onConfirm: () => {
        left.current = true;
        void save(removeTeam(teamId)).then((result) => {
          if (result.status === "refused") left.current = false;
          else navigation.goBack();
        });
      },
    });

  return (
    <SettingsScreen title={team.name}>
      <ScreenScrollView
        className="flex-1"
        keyboardShouldPersistTaps="handled"
        keyboardDismissMode="on-drag"
        contentInsetAdjustmentBehavior="automatic"
        contentContainerClassName="gap-6 px-5 pt-4"
        contentContainerStyle={{ paddingBottom: Math.max(insets.bottom, 18) + 18 }}
      >
        {server.readOnlyReason === null ? null : (
          <Text className="px-2 text-sm text-foreground-muted">{server.readOnlyReason}</Text>
        )}
        <SettingsSection title={server.label}>
          <TeamTextField
            label={gt("Name")}
            placeholder={gt("Name of the team")}
            value={team.name}
            maxLength={MAX_TEAM_NAME_LENGTH}
            editable={!readOnly}
            required={gt("A team needs a name.")}
            save={(name) => saveText((current) => ({ ...current, name }))}
          />
        </SettingsSection>
        {(["lead", ...AGENT_TEAM_ROLES] as const).map((part) => {
          const selection = memberModel(team, part);
          const model = selection === null ? null : teamModel(config, selection, m);
          const role = part === "lead" ? null : teamRoleDescription(part, m);
          const title = part === "lead" ? gt("Lead") : teamRoleName(part, m);
          return (
            <SettingsSection
              key={part}
              title={title}
              footer={
                role?.detail ??
                gt("You talk to this one. It hands out the work and gives you the answer.")
              }
            >
              <ListRow
                label={model?.name ?? gt("Not set")}
                description={model?.detail ?? role?.unset}
                disabled={readOnly}
                onPress={() =>
                  navigation.navigate("SettingsTeamModel", { environmentId, teamId, part })
                }
              />
              {part !== "lead" && model && readOnlyNotEnforced(part, model.driver) ? (
                <Text className="px-4 pb-3 text-sm text-warning-foreground">
                  <T>This provider may still change files. Read-only work isn't enforced for it.</T>
                </Text>
              ) : null}
              {part !== "lead" && model ? (
                <>
                  <View className="border-t border-border-subtle">
                    <TeamTextField
                      label={gt("{role} instructions", { role: title })}
                      placeholder={gt("For example: list file paths with line numbers.")}
                      value={team.roles[part]?.instructions ?? ""}
                      maxLength={MAX_TEAM_INSTRUCTIONS_LENGTH}
                      multiline
                      editable={!readOnly}
                      save={(text) =>
                        saveText((current) => setTeamRoleInstructions(current, part, text))
                      }
                    />
                  </View>
                  <View className="border-t border-border-subtle">
                    <ListActionRow
                      label={gt("Remove model")}
                      disabled={disabled}
                      onPress={() => edit((current) => setTeamRoleModel(current, part, null))}
                    />
                  </View>
                </>
              ) : null}
            </SettingsSection>
          );
        })}
        <SettingsSection
          title={gt("Flow", { $context: "how a team lead goes through the steps" })}
          footer={gt("How the lead goes through research, planning, implementation and review.")}
        >
          {FLOWS.map((choice, index) => (
            <ListChoiceRow
              key={choice.flow}
              label={m(choice.label)}
              description={m(choice.description)}
              selected={team.flow === choice.flow}
              separated={index > 0}
              disabled={disabled}
              onPress={() => edit((current) => ({ ...current, flow: choice.flow }))}
            />
          ))}
        </SettingsSection>
        <SettingsSection>
          <SettingsSwitchRow
            icon="checkmark.circle"
            label={gt("Ask me before changing files")}
            subtitle={gt(
              "The lead shows you its plan first. Research and review can start before that.",
            )}
            value={team.planApproval}
            disabled={disabled}
            onValueChange={(planApproval) => edit((current) => ({ ...current, planApproval }))}
          />
          <View className="border-t border-border-subtle">
            <NumberRow
              label={gt("Workers at once")}
              description={gt("Only one of them may change files at a time.")}
              value={team.maxParallel}
              options={WORKER_COUNTS}
              disabled={disabled}
              onSelect={(maxParallel) => edit((current) => ({ ...current, maxParallel }))}
            />
          </View>
          <View className="border-t border-border-subtle">
            <NumberRow
              label={gt("Fix rounds after a failed review")}
              description={gt("How often the lead may try to fix things before it has to ask you.")}
              value={team.maxReviewRounds}
              options={FIX_ROUNDS}
              disabled={disabled}
              onSelect={(maxReviewRounds) => edit((current) => ({ ...current, maxReviewRounds }))}
            />
          </View>
        </SettingsSection>
        <SettingsSection footer={server.defaultLockedReason ?? undefined}>
          <SettingsSwitchRow
            icon="person.2"
            label={gt("Use for new threads")}
            subtitle={gt(
              "In every project without a choice of its own. Threads you already have stay as they are.",
            )}
            value={config.settings.defaultAgentTeamId === teamId}
            disabled={disabled || server.defaultLockedReason !== null}
            onValueChange={(on) => void save(() => ({ defaultAgentTeamId: on ? teamId : null }))}
          />
        </SettingsSection>
        <SettingsSection>
          <ListActionRow
            icon="doc.on.doc"
            label={gt("Duplicate")}
            disabled={disabled}
            onPress={() => void duplicate()}
          />
          <View className="border-t border-border-subtle">
            <ListActionRow
              icon="trash"
              tone="danger"
              label={gt("Delete team")}
              disabled={disabled}
              onPress={remove}
            />
          </View>
        </SettingsSection>
      </ScreenScrollView>
    </SettingsScreen>
  );
}

/** A number picked from a menu. A stored one outside the choices shows as it is. */
function NumberRow(props: {
  readonly label: string;
  readonly description: string;
  readonly value: number;
  readonly options: ReadonlyArray<number>;
  readonly disabled: boolean;
  readonly onSelect: (value: number) => void;
}) {
  const gt = useGT();
  const row = (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={gt("{label}, {value}", {
        label: props.label,
        value: String(props.value),
      })}
      accessibilityState={{ disabled: props.disabled }}
      disabled={props.disabled}
      className="min-h-14 flex-row items-center gap-3 px-4 py-3 active:opacity-70 disabled:opacity-45"
    >
      <View className="min-w-0 flex-1 gap-1">
        <Text textRole="body" className="text-foreground">
          {props.label}
        </Text>
        <Text textRole="footnote" className="text-foreground-muted">
          {props.description}
        </Text>
      </View>
      <Text textRole="footnote" className="text-foreground-muted">
        {String(props.value)}
      </Text>
      <SymbolView
        name="chevron.down"
        size={14}
        tintColorClassName="accent-chevron"
        type="monochrome"
      />
    </Pressable>
  );
  if (props.disabled) return row;
  return (
    <Menu
      actions={props.options.map((option) => ({
        id: String(option),
        title: String(option),
        state: option === props.value ? "on" : undefined,
      }))}
      onPressAction={({ nativeEvent }) => {
        const value = Number(nativeEvent.event);
        if (value !== props.value) props.onSelect(value);
      }}
    >
      {row}
    </Menu>
  );
}

/**
 * Saves when editing ends or the field goes away, not on each key. A refused save keeps the text
 * and says why.
 */
function TeamTextField(props: {
  readonly label: string;
  readonly placeholder: string;
  readonly value: string;
  readonly maxLength: number;
  readonly multiline?: boolean;
  readonly editable: boolean;
  /** What to say when the field is left empty; absent if it may be. */
  readonly required?: string;
  readonly save: (text: string) => Promise<string | null>;
}) {
  const gt = useGT();
  const [draft, setDraft] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const typed = useRef<string | null>(null);
  const sending = useRef<string | null>(null);
  const mounted = useRef(true);
  const clear = () => {
    typed.current = null;
    setDraft(null);
    setError(null);
  };
  const commit = async () => {
    const text = typed.current;
    if (text === null || text === sending.current) return;
    const value = text.trim();
    if (value === props.value) return clear();
    if (value === "" && props.required !== undefined) {
      setError(props.required);
      return;
    }
    sending.current = text;
    const refused = await props.save(value);
    sending.current = null;
    if (refused === null) {
      if (typed.current === text && mounted.current) clear();
      return;
    }
    const message = gt("Not saved: {error}", { error: refused });
    if (mounted.current) setError(message);
    else Dialog.alert(props.label, message);
  };
  // Android Back hides the keyboard without ending editing, so leaving saves too.
  const leave = useEffectEvent(() => {
    mounted.current = false;
    void commit();
  });
  // oxlint-disable-next-line t3code/no-unreasoned-state-sync -- saves unsent team text to server settings when the field unmounts
  useEffect(() => {
    mounted.current = true;
    return () => leave();
  }, []);
  return (
    <View className="gap-2 px-4 py-3">
      <Text className="text-sm text-foreground-muted">{props.label}</Text>
      <AppTextInput
        accessibilityLabel={props.label}
        placeholder={props.placeholder}
        value={draft ?? props.value}
        maxLength={props.maxLength}
        multiline={props.multiline}
        editable={props.editable}
        autoCapitalize="sentences"
        onChangeText={(text) => {
          typed.current = text;
          setDraft(text);
          setError(null);
        }}
        onEndEditing={() => void commit()}
        className={
          props.multiline
            ? "min-h-20 rounded-xl px-0 py-1 text-base text-foreground"
            : "min-h-8 text-base text-foreground"
        }
      />
      {error === null ? null : (
        <Text accessibilityRole="alert" className="text-sm text-danger-foreground">
          {error}
        </Text>
      )}
    </View>
  );
}

export function SettingsTeamModelRouteScreen({
  route,
}: StaticScreenProps<TeamParams & { readonly part: TeamPart }>) {
  const gt = useGT();
  const environment = useTeamServerEnvironments().find(
    (entry) => entry.environmentId === route.params.environmentId,
  );
  if (!environment) {
    return (
      <SettingsScreen title={gt("Team")}>
        <Text className="p-5 text-base text-foreground-muted">
          <T>Select a connected environment.</T>
        </Text>
      </SettingsScreen>
    );
  }
  return <TeamModelPicker environment={environment} {...route.params} />;
}

function TeamModelPicker(
  props: TeamParams & { readonly part: TeamPart; readonly environment: SettingsTarget },
) {
  const gt = useGT();
  const m = useMessages();
  const navigation = useNavigation();
  const server = useTeamServer(props.environment);
  const config = server?.config;
  const { environmentId } = props.environment;
  const teamId = AgentTeamId.make(props.teamId);
  const team = config && agentTeamById(config.settings.agentTeams, teamId);
  const selected = team ? memberModel(team, props.part) : null;
  const models = buildModelOptions(config, selected, undefined, null);
  const option = models.find(
    (entry) =>
      entry.selection.instanceId === selected?.instanceId &&
      entry.selection.model === selected.model,
  );
  const save = async (change: (team: AgentTeam) => AgentTeam) => {
    const result = await writeTeamSettings(environmentId, editTeam(teamId, change));
    if (result.status === "refused") {
      Dialog.alert(gt("Could not save settings"), result.error);
    }
  };
  if (!config) return null;
  return (
    <ThreadSettingsPickerScreen
      modelOnly
      title={props.part === "lead" ? gt("Lead") : teamRoleName(props.part, m)}
      environmentId={environmentId}
      projectId={null}
      cwd={null}
      providerGroups={groupByProvider(models)}
      selectedModel={selected}
      prompt=""
      onPromptChange={() => {}}
      onSelectModel={(model) =>
        void save((current) => withModel(current, props.part, model.selection))
      }
      optionDescriptors={resolveProviderOptionDescriptors({
        capabilities: option?.capabilities,
        selections: selected?.options,
      })}
      onUpdateOptionSelections={(options) =>
        void save((current) => {
          const model = memberModel(current, props.part);
          return model ? withModel(current, props.part, { ...model, options }) : current;
        })
      }
      runtimeMode="full-access"
      onUpdateRuntimeMode={() => {}}
      onClose={() => navigation.goBack()}
    />
  );
}
