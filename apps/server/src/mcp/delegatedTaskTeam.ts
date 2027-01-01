import {
  type AgentTeam,
  type AgentTeamRole,
  type ModelSelection,
  type OrchestrationV2ThreadAccess,
  type OrchestratorMcpDelegateTaskInput,
} from "@t3tools/contracts";

import { isAgentTeamRole } from "../orchestration-v2/agentTeamBrief.ts";

type DelegateTarget = Exclude<OrchestratorMcpDelegateTaskInput["target"], string | undefined>;

export const teamRoleAccess = (role: AgentTeamRole): OrchestrationV2ThreadAccess | undefined =>
  role === "implementation" ? undefined : "read-only";

export interface TeamAssignment {
  /** In the order to try them. More than one only for a role with backup models. */
  readonly targets: readonly [DelegateTarget | undefined, ...Array<DelegateTarget>];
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
    return { targets: [target], access: undefined, instructions: undefined };
  }
  const member = team.roles[role];
  const callerNamedModel =
    target?.providerInstanceId !== undefined ||
    target?.driverKind !== undefined ||
    target?.model !== undefined;
  const memberTarget = (
    selection: ModelSelection,
    options = selection.options,
  ): DelegateTarget => ({
    ...target,
    providerInstanceId: selection.instanceId,
    model: selection.model,
    options: options ?? [],
  });
  const backups = new Map(
    (member?.fallbacks ?? []).map((selection) => [
      JSON.stringify([selection.instanceId, selection.model]),
      selection,
    ]),
  );
  if (member !== undefined) {
    backups.delete(JSON.stringify([member.modelSelection.instanceId, member.modelSelection.model]));
  }
  return {
    targets:
      member === undefined || callerNamedModel
        ? [target]
        : [
            // Options the caller gave without a model were meant for the role's first one.
            memberTarget(member.modelSelection, target?.options ?? member.modelSelection.options),
            ...Array.from(backups.values(), (selection) => memberTarget(selection)),
          ],
    access: teamRoleAccess(role),
    instructions: member?.instructions,
  };
}
