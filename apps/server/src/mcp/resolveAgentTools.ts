import type { ProjectId, ServerSettings } from "@t3tools/contracts";
import type { McpProviderSessionTools } from "@t3tools/provider-core/server/mcpSession";
import { resolveProjectSettings } from "@t3tools/shared/projectSettings";

/** A project's tools from settings with secrets filled in; disabled servers are dropped. */
export function resolveAgentTools(
  settings: ServerSettings,
  projectId: ProjectId,
): McpProviderSessionTools {
  const effective = resolveProjectSettings(settings, projectId).settings;
  const servers = Object.entries(effective.mcpServers)
    .filter(([, server]) => server.enabled)
    .map(([name, server]) => ({ name, transport: server.transport }))
    .toSorted((left, right) => left.name.localeCompare(right.name));
  return agentTools(servers, effective.disabledSkills);
}

export function agentTools(
  servers: McpProviderSessionTools["servers"],
  skills: ReadonlyArray<string>,
): McpProviderSessionTools {
  const disabledSkills = [...new Set(skills)].toSorted();
  const fingerprint =
    servers.length === 0 && disabledSkills.length === 0
      ? ""
      : JSON.stringify({ servers, disabledSkills });
  return { servers, disabledSkills, fingerprint };
}
