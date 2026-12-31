import {
  type AgentTeam,
  type AgentTeamRole,
  type OrchestrationV2ThreadAccess,
  type OrchestratorMcpDelegateTaskInput,
} from "@t3tools/contracts";

import { isAgentTeamRole } from "../orchestration-v2/agentTeamBrief.ts";

type DelegateTarget = Exclude<OrchestratorMcpDelegateTaskInput["target"], string | undefined>;

export const teamRoleAccess = (role: AgentTeamRole): OrchestrationV2ThreadAccess | undefined =>
  role === "implementation" ? undefined : "read-only";

export interface TeamAssignment {
  readonly target: DelegateTarget | undefined;
  readonly access: OrchestrationV2ThreadAccess | undefined;
  readonly instructions: string | undefined;
}

/**
 * Who does a delegated task. A team's role supplies the model unless the caller names one, and
 * always decides access, so naming a model cannot turn a reviewer into a writer.
 */
export function assignDelegatedTask(
  team: AgentTeam | undefined,
  input: Pick<OrchestratorMcpDelegateTaskInput, "role"> & {
    readonly target?: DelegateTarget | undefined;
  },
): TeamAssignment {
  const { role, target } = input;
  if (team === undefined || !isAgentTeamRole(role)) {
    return { target, access: undefined, instructions: undefined };
  }
  const member = team.roles[role];
  const callerNamedModel =
    target?.providerInstanceId !== undefined ||
    target?.driverKind !== undefined ||
    target?.model !== undefined;
  return {
    target:
      member === undefined || callerNamedModel
        ? target
        : {
            ...target,
            providerInstanceId: member.modelSelection.instanceId,
            model: member.modelSelection.model,
            options: target?.options ?? member.modelSelection.options ?? [],
          },
    access: teamRoleAccess(role),
    instructions: member?.instructions,
  };
}
