import {
  AuthSettingsWriteScope,
  DEFAULT_SERVER_SETTINGS,
  type EnvironmentId,
  type ServerConfig,
} from "@t3tools/contracts";
import { useMessages } from "gt-react-native";

import { useEnvironmentServerConfig } from "../../state/entities";
import { useEnvironments, type EnvironmentPresentation } from "../../state/environments";
import { useTeamSettings } from "../../state/agent-team-writer";
import { useEnvironmentScopeDenied } from "../../state/session";
import { teamServerState, type TeamServerState } from "./agentTeamSettings";
import type { SettingsTarget } from "./settings-environment-filter";

export interface TeamServer extends TeamServerState {
  readonly environmentId: EnvironmentId;
  readonly label: string;
  /** The server's config, with its settings as last saved from here. */
  readonly config: ServerConfig;
  readonly pending: boolean;
}

/** The servers that have told us their settings; an offline one can be read. */
export function useTeamServerEnvironments(): ReadonlyArray<SettingsTarget> {
  const { environments } = useEnvironments();
  return environments.filter(
    (entry: EnvironmentPresentation): entry is SettingsTarget => entry.serverConfig !== null,
  );
}

/** One server's teams and whether they can change; null until its config is known. */
export function useTeamServer(environment: SettingsTarget): TeamServer | null {
  const m = useMessages();
  const { environmentId } = environment;
  const writeDenied = useEnvironmentScopeDenied(environmentId, AuthSettingsWriteScope);
  const streamed = useEnvironmentServerConfig(environmentId);
  const { settings, pending } = useTeamSettings(
    environmentId,
    streamed?.settings ?? DEFAULT_SERVER_SETTINGS,
  );
  if (streamed === null) return null;
  const config = { ...streamed, settings };
  return {
    environmentId,
    label: environment.label,
    config,
    pending,
    ...teamServerState(
      { config, connected: environment.connection.phase === "connected", writeDenied },
      m,
    ),
  };
}
