import {
  agentTeamById,
  type AgentTeamEntry,
  resolveDraftAgentTeam,
  sortAgentTeams,
  supportsAgentTeams,
  teamSummary,
  threadCanHaveTeam,
} from "@t3tools/client-runtime/state/agent-teams";
import type {
  AgentTeam,
  AgentTeamId,
  ModelSelection,
  OrchestrationV2AppThreadLineage,
  ProjectId,
  ServerConfig,
} from "@t3tools/contracts";

import { m, type MessageResolver } from "../i18n/messages";

/** What the team picker offers; null hides it. */
export interface AgentTeamPicker {
  readonly teams: ReadonlyArray<AgentTeamEntry>;
  readonly selected: AgentTeamEntry | null;
  readonly disabled: boolean;
}

/** Whether to offer Teams at all. Reads last known configs, so going offline changes nothing. */
export const anyServerSupportsTeams = (configs: ReadonlyMap<unknown, ServerConfig>): boolean =>
  [...configs.values()].some(supportsAgentTeams);

export function agentTeamPicker(input: {
  readonly config: ServerConfig | null | undefined;
  /** Null for a task that has no thread yet. */
  readonly thread: { readonly lineage: OrchestrationV2AppThreadLineage } | null;
  readonly teamId: AgentTeamId | null | undefined;
  readonly operateDenied: boolean;
}): AgentTeamPicker | null {
  const { config, thread } = input;
  if (!config || !supportsAgentTeams(config)) return null;
  const teams = sortAgentTeams(config.settings.agentTeams);
  if (teams.length === 0 || (thread !== null && !threadCanHaveTeam(thread))) return null;
  return {
    teams,
    selected: teams.find((entry) => entry.id === input.teamId) ?? null,
    disabled: input.operateDenied,
  };
}

/** The team a new task shows and starts with; see `resolveDraftAgentTeam` for `pick`. */
export function newTaskAgentTeam(
  config: ServerConfig | null | undefined,
  projectId: ProjectId | null,
  pick: AgentTeamId | null | undefined,
): AgentTeamEntry | null {
  return config && supportsAgentTeams(config)
    ? resolveDraftAgentTeam(config.settings, projectId, pick)
    : null;
}

/**
 * The `agentTeamId` a queued task launches with: absent leaves the choice to the server, for a
 * server without teams or a task queued before them. A team deleted meanwhile is none.
 */
export function queuedAgentTeamId(
  config: ServerConfig,
  queued: AgentTeamId | null | undefined,
): AgentTeamId | null | undefined {
  if (!supportsAgentTeams(config) || queued === undefined) return undefined;
  return agentTeamById(config.settings.agentTeams, queued) === undefined ? null : queued;
}

export function agentTeamSummary(
  team: AgentTeam,
  config: ServerConfig | null | undefined,
  resolve: MessageResolver = m,
): string {
  const modelName = (selection: ModelSelection) =>
    config?.providers
      .find((provider) => provider.instanceId === selection.instanceId)
      ?.models.find((model) => model.slug === selection.model)?.name ?? selection.model;
  return teamSummary(team, modelName, resolve);
}
