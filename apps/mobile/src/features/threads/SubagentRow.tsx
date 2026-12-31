import { scopeProjectRef, scopeThreadRef } from "@t3tools/client-runtime/environment";
import {
  normalizeProviderAccentColor,
  resolveProviderInstanceDisplayName,
  shouldShowInstanceBadge,
} from "@t3tools/client-runtime/state/provider-instance-display";
import {
  resolveSubagentMetadata,
  subagentCardDetail,
} from "@t3tools/client-runtime/state/subagent-display";
import {
  teamRoleName,
  teamVerdictText,
  type TeamChildTask,
} from "@t3tools/client-runtime/state/agent-teams";
import { formatSubagentEffort } from "@t3tools/client-runtime/state/thread-execution";
import type { EnvironmentId, OrchestrationV2Subagent } from "@t3tools/contracts";
import { msg, T, useMessages, Var } from "gt-react-native";
import type { ReactNode } from "react";
import { View } from "react-native";

import { AppText as Text } from "../../components/ui/AppText";
import { SymbolView } from "../../components/ui/AppSymbol";
import { ProviderIcon, ProviderInstanceIcon } from "../../components/ProviderIcon";
import { cn } from "../../lib/cn";
import { useEnvironmentServerConfig, useProject, useThreadShell } from "../../state/entities";
import { SUBAGENT_TONE_TEXT_CLASS, SubagentStatusDot } from "./SubagentStatusDot";
import { resolveSubagentRowPresentation } from "./threadAgentsPresentation";

type SubagentRowSubagent = Pick<
  OrchestrationV2Subagent,
  | "threadId"
  | "childThreadId"
  | "model"
  | "modelSelection"
  | "driver"
  | "providerInstanceId"
  | "title"
  | "prompt"
  | "status"
  | "progress"
  | "result"
  | "remoteChild"
>;

export function SubagentRow(props: {
  readonly environmentId: EnvironmentId;
  readonly subagent: SubagentRowSubagent;
  readonly elapsed: ReactNode;
  /** The task runs in a linked environment this app is connected to. */
  readonly canOpenRemote?: boolean;
  /** What its thread does for the team. */
  readonly team?: TeamChildTask | undefined;
}) {
  const messages = useMessages();
  const presentation = resolveSubagentRowPresentation(
    props.subagent,
    props.canOpenRemote,
    messages,
  );
  const detail = subagentCardDetail(presentation.detail);
  // The verdict button beside the row says it in place of "Completed".
  const judged = isJudged(props.subagent, props.team);
  return (
    <View className="flex-row gap-3">
      <View className="h-5 justify-center">
        <SubagentStatusDot tone={presentation.tone} placement="sheet" />
      </View>
      <View className="min-w-0 flex-1 gap-1">
        <View className="min-h-5 flex-row items-center gap-2">
          <View className="min-w-0 flex-1 flex-row items-baseline gap-1.5">
            <Text
              numberOfLines={1}
              className="min-w-0 shrink font-t3-medium text-sm text-foreground"
            >
              {presentation.title}
            </Text>
            {judged ? null : (
              <>
                <Text
                  accessibilityElementsHidden
                  importantForAccessibility="no"
                  className="shrink-0 text-xs text-foreground-muted"
                >
                  ·
                </Text>
                <Text
                  className={cn(
                    "shrink-0 text-xs font-t3-medium",
                    SUBAGENT_TONE_TEXT_CLASS[presentation.tone],
                  )}
                >
                  {presentation.statusLabel}
                </Text>
              </>
            )}
            {presentation.runsOn !== null ? (
              <Text numberOfLines={1} className="shrink text-xs text-foreground-muted">
                <T>
                  on <Var>{presentation.runsOn}</Var>
                </T>
              </Text>
            ) : null}
          </View>
          {props.elapsed}
          {presentation.canOpenThread ? (
            <SymbolView name="chevron.right" size={12} tintColorClassName="accent-icon-subtle" />
          ) : null}
        </View>
        <SubagentMetadata
          environmentId={props.environmentId}
          subagent={props.subagent}
          team={props.team}
        />
        {detail ? (
          <Text
            numberOfLines={3}
            className={cn(
              "text-xs text-foreground-muted",
              presentation.tone === "failed" && SUBAGENT_TONE_TEXT_CLASS.failed,
            )}
          >
            {detail}
          </Text>
        ) : null}
      </View>
    </View>
  );
}

/** Whether a finished review's verdict stands for the row's status. */
export function isJudged(
  subagent: Pick<OrchestrationV2Subagent, "status">,
  team: TeamChildTask | undefined,
): boolean {
  return (
    subagent.status === "completed" &&
    team?.verdict !== undefined &&
    teamVerdictText(team.verdict.outcome) !== null
  );
}

function SubagentMetadata(props: {
  readonly environmentId: EnvironmentId;
  readonly subagent: SubagentRowSubagent;
  readonly team: TeamChildTask | undefined;
}) {
  const { environmentId, subagent, team } = props;
  const messages = useMessages();
  // A task in a linked environment runs a provider instance of that environment.
  const config = useEnvironmentServerConfig(subagent.remoteChild?.environmentId ?? environmentId);
  const providers = (config?.providers ?? []).map((candidate) => {
    const rawConfig = config?.settings.providerInstances[candidate.instanceId]?.config;
    const instanceConfig =
      rawConfig !== null && typeof rawConfig === "object"
        ? (rawConfig as Readonly<Record<string, unknown>>)
        : null;
    const agentId = instanceConfig?.source === "local" ? undefined : instanceConfig?.agentId;
    return {
      ...candidate,
      driverKind: candidate.driver,
      accentColor: normalizeProviderAccentColor(candidate.accentColor),
      acpRegistryAgentId: typeof agentId === "string" ? agentId.trim() || undefined : undefined,
    };
  });
  const provider = providers.find(
    (candidate) => candidate.instanceId === subagent.providerInstanceId,
  );
  const showBadge = provider !== undefined && shouldShowInstanceBadge(provider, providers);
  // A remote task's own driver is only a "remote" label.
  const driver =
    provider?.driver ?? (subagent.remoteChild === undefined ? subagent.driver : undefined);
  const parent = useThreadShell(scopeThreadRef(environmentId, subagent.threadId))?.source;
  const child = useThreadShell(
    subagent.childThreadId === null ? null : scopeThreadRef(environmentId, subagent.childThreadId),
  )?.source;
  const parentProject = useProject(
    parent ? scopeProjectRef(environmentId, parent.projectId) : null,
  );
  const childProject = useProject(child ? scopeProjectRef(environmentId, child.projectId) : null);
  // A team's worker shows its thread's model, else its newest task's.
  const selection =
    team === undefined
      ? subagent.modelSelection
      : (child?.modelSelection ?? team.modelSelection ?? subagent.modelSelection);
  const { modelLabel, modelSlug, workspace } = resolveSubagentMetadata(
    {
      model: team === undefined || selection === undefined ? subagent.model : null,
      modelSelection: selection,
      provider,
      parentThread: parent,
      childThread: child,
      parentProject,
      childProject,
    },
    messages,
  );
  const branchLabel = messages(msg("Branch", { $context: "field label" }));
  const effort = formatSubagentEffort({ modelSlug, modelSelection: selection, provider });
  return (
    <View className="min-w-0 flex-row items-center gap-1.5">
      {showBadge ? (
        <ProviderInstanceIcon
          provider={provider.driver}
          iconUrl={provider.iconUrl}
          size={12}
          displayName={resolveProviderInstanceDisplayName(provider)}
          accentColor={provider.accentColor}
          showBadge
        />
      ) : driver === undefined ? (
        <SymbolView name="robot" size={11} tintColorClassName="accent-icon-muted" />
      ) : (
        <ProviderIcon provider={driver} iconUrl={provider?.iconUrl} size={12} />
      )}
      <Text className="min-w-0 shrink text-xs text-foreground-muted" numberOfLines={1}>
        {team
          ? `${teamRoleName(team.role, messages)} · `
          : provider
            ? `${resolveProviderInstanceDisplayName(provider)} · `
            : ""}
        {modelLabel}
        {effort ? ` · ${effort}` : ""}
      </Text>
      {workspace.map(({ label, value }) => (
        // Preserve the label against flattening without making it a separate accessibility stop.
        <View
          key={label}
          collapsable={false}
          accessibilityLabel={`${label}: ${value}`}
          className="min-w-0 shrink flex-row items-center gap-1.5"
        >
          <Text className="text-xs text-foreground-muted">·</Text>
          <SymbolView
            name={label === branchLabel ? "arrow.triangle.branch" : "folder"}
            size={11}
            tintColorClassName="accent-icon-muted"
          />
          <Text className="min-w-0 shrink text-xs text-foreground-muted" numberOfLines={1}>
            {value}
          </Text>
        </View>
      ))}
    </View>
  );
}
