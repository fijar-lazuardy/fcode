import {
  type AgentTeam,
  type AgentTeamBrief,
  type AgentTeamBriefContent,
  type AgentTeamId,
  AgentTeamRole,
  type OrchestrationV2AppThread,
  type OrchestrationV2Run,
  type RunId,
  type ServerSettings,
} from "@t3tools/contracts";

export const TEAM_BRIEF_NO_TEAM_MESSAGE =
  "This thread does not lead an agent team, so team_brief cannot be used here.";

export const TEAM_PLAN_APPROVAL_QUESTION_ID = "team_plan_approval";
export const TEAM_PLAN_APPROVE_OPTION_VALUE = "approve_plan";
export const TEAM_PLAN_REQUEST_CHANGES_OPTION_VALUE = "request_changes";
export const TEAM_PLAN_ONLY_USER_ERROR = "Only the user can answer this request.";
export const TEAM_PLAN_NO_PLAN_ERROR = "There is no plan to approve yet.";
export const TEAM_PLAN_REWOUND_ERROR =
  "You rewound past this plan. Send the lead a message to go on.";
export const TEAM_PLAN_APPROVED_MESSAGE =
  "The user approved the team plan. You may now hand out work that changes files. Changing the brief would cancel this approval.";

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

export function hasTeamBriefPlan(brief: Pick<AgentTeamBrief, "plan"> | null | undefined): boolean {
  return trimmedOptional(brief?.plan) !== undefined;
}

/** The runs whose status `isTeamBriefApproved` needs. */
export const teamBriefRunIds = (
  brief: Pick<AgentTeamBrief, "decision"> | null | undefined,
): ReadonlyArray<RunId> => (brief?.decision?.afterRunId == null ? [] : [brief.decision.afterRunId]);

/** A decision counts for the revision and team it was made on, until its run is rewound. */
export function isTeamBriefApproved(
  brief: Pick<AgentTeamBrief, "revisionId" | "decision"> | null | undefined,
  teamId: AgentTeamId | null | undefined,
  runs: ReadonlyArray<Pick<OrchestrationV2Run, "id" | "status">>,
): boolean {
  const decision = brief?.decision;
  return (
    teamId != null &&
    decision?.status === "approved" &&
    decision.revisionId === brief?.revisionId &&
    decision.teamId === teamId &&
    !runs.some((run) => run.id === decision.afterRunId && run.status === "rolled_back")
  );
}

export function latestActiveOrCompletedRunId(
  runs: ReadonlyArray<Pick<OrchestrationV2Run, "id" | "ordinal" | "status">>,
): RunId | null {
  return (
    runs
      .filter(
        (run) =>
          run.status !== "queued" && run.status !== "cancelled" && run.status !== "rolled_back",
      )
      .reduce<Pick<OrchestrationV2Run, "id" | "ordinal" | "status"> | undefined>(
        (latest, run) => (latest === undefined || run.ordinal > latest.ordinal ? run : latest),
        undefined,
      )?.id ?? null
  );
}

export function teamBriefApprovalRefusal(
  brief: AgentTeamBrief | null | undefined,
  teamId: AgentTeamId | null | undefined,
  runs: ReadonlyArray<Pick<OrchestrationV2Run, "id" | "status">>,
  pendingQuestionStillOpen?: boolean,
): string | undefined {
  if (!hasUsableTeamBrief(brief)) {
    return "This team requires plan approval before changing files. Call team_brief with a goal, at least one doneWhen check, and a plan, then wait for the user to approve it.";
  }
  if (!hasTeamBriefPlan(brief)) {
    return "This team requires plan approval before changing files. Add a plan with team_brief and wait for the user to approve it.";
  }
  if (isTeamBriefApproved(brief, teamId, runs)) return undefined;
  if (brief.pendingApprovalRequestId !== undefined && pendingQuestionStillOpen !== false) {
    return "Waiting for the user to approve the current plan before changing files. Wait for the user's response, or revise the plan with team_brief. Read-only roles can still run.";
  }
  if (
    brief.decision?.revisionId === brief.revisionId &&
    brief.decision.teamId === teamId &&
    brief.decision.status === "changes_requested"
  ) {
    return "The user asked for changes to the plan before changing files. Update the brief with team_brief and wait for approval.";
  }
  return "The current plan is not approved. Call team_brief again to ask the user.";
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

export function formatTeamBriefForApproval(
  brief: Pick<AgentTeamBrief, "goal" | "doneWhen" | "limits" | "plan">,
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
  const plan = trimmedOptional(brief.plan);
  if (plan !== undefined) {
    lines.push("", "Plan:", plan);
  }
  return lines.join("\n");
}

export function formatTeamPlanChangesRequestedMessage(feedback: string | undefined): string {
  const trimmed = trimmedOptional(feedback);
  return trimmed !== undefined
    ? `The user asked for changes to the team plan:\n\n${trimmed}\n\nUpdate the brief with team_brief to ask again.`
    : "The user asked for changes to the team plan but gave no details. Ask what to change.";
}

export function formatTeamPlanApprovedWithEditsMessage(
  brief: Pick<AgentTeamBrief, "goal" | "doneWhen" | "limits" | "plan">,
): string {
  return `The user edited the team plan and approved it. The brief below is already saved, so do not call team_brief: that would cancel this approval. You may now hand out work that changes files.\n\n${formatTeamBriefForApproval(brief)}`;
}

export function parseTeamPlanApprovalAnswer(answer: string | ReadonlyArray<string> | undefined): {
  readonly decision: "approve" | "request_changes";
  readonly feedback: string | undefined;
} {
  const rawValues = answer === undefined ? [] : typeof answer === "string" ? [answer] : answer;
  const nonEmpty = rawValues.filter((entry) => entry.trim().length > 0);
  if (nonEmpty.length === 1 && nonEmpty[0] === TEAM_PLAN_APPROVE_OPTION_VALUE) {
    return { decision: "approve", feedback: undefined };
  }
  const feedbackParts = nonEmpty
    .map((entry) => entry.trim())
    .filter((entry) => entry !== TEAM_PLAN_REQUEST_CHANGES_OPTION_VALUE);
  return {
    decision: "request_changes",
    feedback: feedbackParts.length > 0 ? feedbackParts.join("\n") : undefined,
  };
}
