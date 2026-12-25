import {
  deleteAgentTeamPatch,
  duplicateAgentTeamPatch,
  editAgentTeamPatch,
  enforcesReadOnly,
  isReadOnlyTeamRole,
  saveAgentTeamPatch,
  supportsAgentTeams,
  agentTeamById,
} from "@t3tools/client-runtime/state/agent-teams";
import { resolveProviderInstanceDisplayName } from "@t3tools/client-runtime/state/provider-instance-display";
import {
  isManagedDriverAllowed,
  isManagedSettingPath,
  isProviderDriverKind,
  type AgentTeam,
  type AgentTeamId,
  type AgentTeamRole,
  type ModelSelection,
  type ServerConfig,
  type ServerSettings,
  type ServerSettingsPatch,
} from "@t3tools/contracts";
import { getProviderOptionCurrentLabel } from "@t3tools/shared/model";
import { msg } from "gt-react-native";

import { m, type MessageResolver } from "../../i18n/messages";
import { buildModelOptions } from "../../lib/modelOptions";
import { resolveProviderOptionDescriptors } from "../../lib/providerOptions";

/** A change to the server's teams, made from them as they are when it is sent; null for nothing. */
export type TeamChange = (settings: ServerSettings) => ServerSettingsPatch | null;

export const editTeam =
  (id: AgentTeamId, change: (team: AgentTeam) => AgentTeam): TeamChange =>
  (settings) =>
    editAgentTeamPatch(settings.agentTeams, id, change);

export const addTeam =
  (id: AgentTeamId, team: AgentTeam): TeamChange =>
  () =>
    saveAgentTeamPatch(id, team);

export const duplicateTeam =
  (sourceId: AgentTeamId, newId: AgentTeamId, resolve: MessageResolver = m): TeamChange =>
  (settings) =>
    duplicateAgentTeamPatch(settings.agentTeams, sourceId, newId, resolve);

export const removeTeam =
  (id: AgentTeamId): TeamChange =>
  (settings) =>
    agentTeamById(settings.agentTeams, id) === undefined
      ? null
      : deleteAgentTeamPatch(settings.defaultAgentTeamId, id);

export interface TeamServerState {
  readonly supported: boolean;
  /** Why the teams can only be read, or null. */
  readonly readOnlyReason: string | null;
  /** Why "Use for new threads" can't change although the teams can. */
  readonly defaultLockedReason: string | null;
}

export function teamServerState(
  input: {
    readonly config: ServerConfig;
    readonly connected: boolean;
    readonly writeDenied: boolean;
  },
  resolve: MessageResolver = m,
): TeamServerState {
  const { config } = input;
  const lockedReason = (path: string) =>
    isManagedSettingPath(config.managedPolicy, path)
      ? resolve(
          msg("Managed by {organization}.", {
            organization: config.managedPolicy!.organization,
          }),
        )
      : null;
  return {
    supported: supportsAgentTeams(config),
    readOnlyReason: !input.connected
      ? resolve(msg("This server is offline. Reconnect to change its teams."))
      : input.writeDenied
        ? resolve(msg("This session can view this server's teams but can't change them."))
        : lockedReason("agentTeams"),
    defaultLockedReason: lockedReason("defaultAgentTeamId"),
  };
}

type Provider = ServerConfig["providers"][number];

const isDriverAllowed = (config: ServerConfig, driver: string) =>
  !isProviderDriverKind(driver) || isManagedDriverAllowed(config.managedPolicy, driver);

function isUsableProvider(config: ServerConfig, provider: Provider): boolean {
  return (
    provider.enabled &&
    provider.availability !== "unavailable" &&
    (provider.status === "ready" || provider.status === "warning") &&
    provider.models.length > 0 &&
    isDriverAllowed(config, provider.driver)
  );
}

/** A new team's lead: the server's default model, else a usable provider's default. */
export function newTeamLead(config: ServerConfig): ModelSelection | null {
  const configured = config.settings.defaultModelSelection;
  if (configured) return configured;
  const usable = new Set<string>(
    config.providers
      .filter((provider) => isUsableProvider(config, provider))
      .map((provider) => provider.instanceId),
  );
  const options = buildModelOptions(config, null, undefined, null).filter((option) =>
    usable.has(option.selection.instanceId),
  );
  return (options.find((option) => option.isDefault) ?? options[0])?.selection ?? null;
}

export interface TeamModel {
  readonly name: string;
  readonly detail: string;
  /** The model can't run now, so work given to it would fail. */
  readonly unavailable: boolean;
  readonly driver: string | undefined;
}

/** How a team's model reads, also when it can no longer run; the selection stays as stored. */
export function teamModel(
  config: ServerConfig,
  selection: ModelSelection,
  resolve: MessageResolver = m,
): TeamModel {
  const provider = config.providers.find((entry) => entry.instanceId === selection.instanceId);
  const model = provider?.models.find((entry) => entry.slug === selection.model);
  const driver =
    provider?.driver ?? config.settings.providerInstances[selection.instanceId]?.driver;
  const providerName = driver
    ? resolveProviderInstanceDisplayName({
        instanceId: selection.instanceId,
        driver,
        displayName: provider?.displayName,
      })
    : selection.instanceId;
  const unavailable = !provider || !model || !isUsableProvider(config, provider);
  const option = resolveProviderOptionDescriptors({
    capabilities: model?.capabilities,
    selections: selection.options,
  }).find((descriptor) => descriptor.type === "select");
  const chosen = option ? getProviderOptionCurrentLabel(option, selection, null) : undefined;
  return {
    name: model?.name ?? selection.model,
    detail: unavailable
      ? resolve(
          msg("{provider} · Unavailable now, so this work would fail. Choose another model.", {
            provider: providerName,
          }),
        )
      : option && chosen
        ? `${providerName} · ${option.label}: ${chosen}`
        : providerName,
    unavailable,
    driver,
  };
}

/** A role that must not write, on a provider that would not stop it. */
export function readOnlyNotEnforced(role: AgentTeamRole, driver: string | undefined): boolean {
  return (
    isReadOnlyTeamRole(role) &&
    driver !== undefined &&
    isProviderDriverKind(driver) &&
    !enforcesReadOnly(driver)
  );
}
