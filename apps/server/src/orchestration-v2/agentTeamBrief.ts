import {
  type AgentTeam,
  type AgentTeamBrief,
  type AgentTeamBriefContent,
  AgentTeamRole,
  type OrchestrationV2AppThread,
  type ServerSettings,
} from "@t3tools/contracts";

export const TEAM_BRIEF_NO_TEAM_MESSAGE =
  "This thread does not lead an agent team, so team_brief cannot be used here.";

/** The thread's team, or undefined when it has none or its team was deleted since. */
export const threadAgentTeam = (
  settings: Pick<ServerSettings, "agentTeams">,
  thread: Pick<OrchestrationV2AppThread, "agentTeamId">,
): AgentTeam | undefined =>
  thread.agentTeamId != null && Object.hasOwn(settings.agentTeams, thread.agentTeamId)
    ? settings.agentTeams[thread.agentTeamId]
    : undefined;

export const isAgentTeamRole = (role: string | undefined): role is AgentTeamRole =>
  AgentTeamRole.literals.some((teamRole) => teamRole === role);

const trimmedOptional = (value: string | undefined): string | undefined => {
  const result = value?.trim();
  return result && result.length > 0 ? result : undefined;
};

export interface NormalizedTeamBriefContent {
  readonly goal: string;
  readonly doneWhen: ReadonlyArray<string>;
  readonly limits: string | undefined;
  readonly plan: string | undefined;
}

export function normalizeTeamBriefContent(
  input: Pick<AgentTeamBriefContent, "goal" | "doneWhen" | "limits" | "plan">,
): NormalizedTeamBriefContent {
  return {
    goal: input.goal.trim(),
    doneWhen: input.doneWhen.map((item) => item.trim()),
    limits: trimmedOptional(input.limits),
    plan: trimmedOptional(input.plan),
  };
}

export function teamBriefContentEqual(
  existing: Pick<AgentTeamBrief, "goal" | "doneWhen" | "limits" | "plan"> | null | undefined,
  next: NormalizedTeamBriefContent,
): boolean {
  if (existing == null) return false;
  const current = normalizeTeamBriefContent(existing);
  return (
    current.goal === next.goal &&
    current.limits === next.limits &&
    current.plan === next.plan &&
    current.doneWhen.length === next.doneWhen.length &&
    current.doneWhen.every((item, index) => item === next.doneWhen[index])
  );
}

export function hasUsableTeamBrief(
  brief: Pick<AgentTeamBrief, "goal" | "doneWhen"> | null | undefined,
): brief is Pick<AgentTeamBrief, "goal" | "doneWhen"> {
  return (
    brief != null &&
    brief.goal.trim().length > 0 &&
    brief.doneWhen.some((item) => item.trim().length > 0)
  );
}

/** Shared brief text put before a team role's task; omits `plan`. */
export function formatTeamBriefForTask(
  brief: Pick<AgentTeamBrief, "goal" | "doneWhen" | "limits">,
): string {
  const lines = [
    `Goal: ${brief.goal.trim()}`,
    "",
    "Done when:",
    ...brief.doneWhen.map((item) => `- ${item.trim()}`),
  ];
  const limits = trimmedOptional(brief.limits);
  if (limits !== undefined) {
    lines.push("", `Limits: ${limits}`);
  }
  return `<team_brief>\n${lines.join("\n")}\n</team_brief>`;
}
