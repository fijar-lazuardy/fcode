import {
  type AgentTeam,
  type AgentTeamBrief,
  type AgentTeamBriefContent,
  type AgentTeamId,
  type AgentTeamMember,
  AgentTeamRole,
  isListedThreadLineage,
  type ModelSelection,
  type OrchestrationV2AppThreadLineage,
  type OrchestrationV2Subagent,
  type OrchestrationV2ThreadProjection,
  type ProjectId,
  ProviderDriverKind,
  type ServerConfig,
  type ServerSettings,
  type ServerSettingsPatch,
  type ThreadId,
} from "@t3tools/contracts";
import { resolveProjectSettings } from "@t3tools/shared/projectSettings";
import { mFallback, msg } from "gt-i18n";
import type { MFunctionType } from "gt-i18n/types";

import { isActiveSubagentStatus } from "./subagentRuntime.ts";
import type { ThreadStructure } from "./models.ts";

// Agent teams without UI. The wording and rules follow the Go desktop (desktop/internal/app/team*.go).

type AgentTeams = ServerSettings["agentTeams"];

export interface AgentTeamEntry {
  readonly id: AgentTeamId;
  readonly team: AgentTeam;
}

/** False for a server that predates teams, where all of them stay hidden. */
export function supportsAgentTeams(config: ServerConfig | null | undefined): boolean {
  return config?.environment.capabilities.agentTeams === true;
}

/** False for a server that would not use a role's backup models. */
export function supportsAgentTeamFallbacks(config: ServerConfig | null | undefined): boolean {
  return config?.environment.capabilities.agentTeamFallbacks === true;
}

export function agentTeamById(
  teams: AgentTeams,
  id: AgentTeamId | null | undefined,
): AgentTeam | undefined {
  return id != null && Object.hasOwn(teams, id) ? teams[id] : undefined;
}

export function sortAgentTeams(teams: AgentTeams): ReadonlyArray<AgentTeamEntry> {
  const compare = (left: string, right: string) => (left < right ? -1 : left > right ? 1 : 0);
  return Object.entries(teams)
    .map(([id, team]) => ({ id: id as AgentTeamId, team }))
    .sort(
      (left, right) =>
        compare(left.team.name.toLowerCase(), right.team.name.toLowerCase()) ||
        compare(left.id, right.id),
    );
}

/** Subagents, side chats and workflow steps do a task; only other threads can lead. */
export function threadCanHaveTeam(thread: {
  readonly lineage: OrchestrationV2AppThreadLineage;
}): boolean {
  return isListedThreadLineage(thread.lineage);
}

/**
 * The team new threads of a project lead. It may be null, or name a team that is gone.
 *
 * @public
 */
export function projectAgentTeamId(
  settings: ServerSettings,
  projectId: ProjectId | null,
): AgentTeamId | null {
  return resolveProjectSettings(settings, projectId).settings.defaultAgentTeamId;
}

/**
 * The team a new thread will lead. `pick` is the composer's choice: undefined follows the
 * project, null is none. An id no team has is none.
 */
export function resolveDraftAgentTeam(
  settings: ServerSettings,
  projectId: ProjectId | null,
  pick: AgentTeamId | null | undefined,
): AgentTeamEntry | null {
  const id = pick === undefined ? projectAgentTeamId(settings, projectId) : pick;
  const team = agentTeamById(settings.agentTeams, id);
  return team === undefined ? null : { id: id!, team };
}

// Roles.

export const AGENT_TEAM_ROLES = AgentTeamRole.literals;

const ROLE_TEXT = {
  research: {
    title: msg("Research", { $context: "team role" }),
    detail: msg("Finds files and facts. Can't change files."),
    unset: msg("The lead does this itself."),
  },
  plan: {
    title: msg("Planning", { $context: "team role" }),
    detail: msg("Works out the steps and risks. Can't change files."),
    unset: msg("The lead does this itself."),
  },
  implementation: {
    title: msg("Implementation", { $context: "team role" }),
    detail: msg("Makes the changes."),
    unset: msg("The lead does this itself."),
  },
  review: {
    title: msg("Review", { $context: "team role" }),
    detail: msg("Checks the changes. Can't change files."),
    unset: msg("The lead does this itself."),
  },
  advisor: {
    title: msg("Advisor", { $context: "team role" }),
    detail: msg("Gives the lead a second opinion on hard decisions. Can't change files."),
    unset: msg("The lead decides alone."),
  },
} satisfies Record<AgentTeamRole, unknown>;

const isTeamRole = (role: string): role is AgentTeamRole => Object.hasOwn(ROLE_TEXT, role);

/** A role or step as the Teams settings call it; one this build does not know as it is. */
export function teamRoleName(role: string, resolve: MFunctionType = mFallback): string {
  return isTeamRole(role) ? resolve(ROLE_TEXT[role].title) : role;
}

/** What a role does, and what happens with no model for it. */
export function teamRoleDescription(
  role: AgentTeamRole,
  resolve: MFunctionType = mFallback,
): { readonly detail: string; readonly unset: string } {
  return { detail: resolve(ROLE_TEXT[role].detail), unset: resolve(ROLE_TEXT[role].unset) };
}

export function isReadOnlyTeamRole(role: AgentTeamRole): boolean {
  return role !== "implementation";
}

// The adapters that refuse a read-only thread's writes; the others may ask or go ahead.
const READ_ONLY_DRIVERS: ReadonlySet<ProviderDriverKind> = new Set(
  ["claudeAgent", "codex", "antigravity", "opencode"].map((driver) =>
    ProviderDriverKind.make(driver),
  ),
);

export function enforcesReadOnly(driver: ProviderDriverKind): boolean {
  return READ_ONLY_DRIVERS.has(driver);
}

/** The lead and who it works with, each model once, then how many backups they have. */
export function teamSummary(
  team: AgentTeam,
  modelName: (selection: ModelSelection) => string,
  resolve: MFunctionType = mFallback,
): string {
  const others = new Set<string>();
  let backups = 0;
  for (const role of AGENT_TEAM_ROLES) {
    const member = team.roles[role];
    if (member === undefined) continue;
    others.add(modelName(member.modelSelection));
    backups += member.fallbacks?.length ?? 0;
  }
  const lead = modelName(team.lead);
  const summary =
    others.size === 0
      ? resolve(msg("{lead} leads, with no one to hand work to"), { lead })
      : resolve(msg("{lead} leads {others}"), { lead, others: [...others].join(", ") });
  return backups === 0
    ? summary
    : `${summary} · ${resolve(msg("{count, plural, one {{count} backup} other {{count} backups}}"), { count: backups })}`;
}

// Editing. A team is replaced whole, so every change spreads the stored one, unknown fields too.

/** @public */
export const MAX_TEAM_NAME_LENGTH = 80;
/** @public */
export const MAX_TEAM_INSTRUCTIONS_LENGTH = 4_000;

export function newAgentTeam(lead: ModelSelection, resolve: MFunctionType = mFallback): AgentTeam {
  return {
    name: resolve(msg("New team")),
    lead,
    roles: {},
    flow: "auto",
    steps: ["research", "plan", "implementation", "review"],
    planApproval: true,
    maxParallel: 4,
    maxReviewRounds: 2,
  };
}

/** @public */
export function saveAgentTeamPatch(id: AgentTeamId, team: AgentTeam): ServerSettingsPatch {
  return { agentTeams: { [id]: team } };
}

/** Changes the team as the server has it now; null when it was deleted. */
export function editAgentTeamPatch(
  teams: AgentTeams,
  id: AgentTeamId,
  change: (team: AgentTeam) => AgentTeam,
): ServerSettingsPatch | null {
  const team = agentTeamById(teams, id);
  return team === undefined ? null : saveAgentTeamPatch(id, change(team));
}

export function duplicateAgentTeamPatch(
  teams: AgentTeams,
  sourceId: AgentTeamId,
  newId: AgentTeamId,
  resolve: MFunctionType = mFallback,
): ServerSettingsPatch | null {
  const team = agentTeamById(teams, sourceId);
  if (team === undefined) return null;
  const copyName = (name: string) => resolve(msg("{name} copy"), { name });
  const room = MAX_TEAM_NAME_LENGTH - copyName("").length;
  // Whole code points, counted as the server counts, so no emoji is cut in half.
  let name = "";
  for (const char of team.name) {
    if (name.length + char.length > room) break;
    name += char;
  }
  return saveAgentTeamPatch(newId, { ...team, name: copyName(name) });
}

export function deleteAgentTeamPatch(
  defaultTeamId: AgentTeamId | null,
  id: AgentTeamId,
): ServerSettingsPatch {
  return {
    agentTeams: { [id]: null },
    ...(defaultTeamId === id ? { defaultAgentTeamId: null } : {}),
  };
}

function withMember(
  team: AgentTeam,
  role: AgentTeamRole,
  member: AgentTeamMember | undefined,
): AgentTeam {
  const { [role]: _previous, ...others } = team.roles;
  return { ...team, roles: member === undefined ? others : { ...others, [role]: member } };
}

/** As the server counts them, without the first choice. */
export const MAX_TEAM_BACKUPS = 8;

const isSameModel = (left: ModelSelection, right: ModelSelection): boolean =>
  left.instanceId === right.instanceId && left.model === right.model;

/** A role's models in the order they are tried: the first choice, then the backups. */
export function teamRoleModels(
  team: AgentTeam,
  role: AgentTeamRole,
): ReadonlyArray<ModelSelection> {
  const member = team.roles[role];
  return member === undefined ? [] : [member.modelSelection, ...(member.fallbacks ?? [])];
}

// The server keeps stored backups when `fallbacks` is left out, so an emptied list is sent as [].
function withRoleModels(
  team: AgentTeam,
  role: AgentTeamRole,
  models: ReadonlyArray<ModelSelection>,
): AgentTeam {
  const [modelSelection, ...fallbacks] = models;
  if (modelSelection === undefined) return withMember(team, role, undefined);
  const member = team.roles[role];
  return withMember(team, role, {
    ...member,
    modelSelection,
    ...(fallbacks.length > 0 || member?.fallbacks !== undefined ? { fallbacks } : {}),
  });
}

/** Changes the model at a place in the order; the same model elsewhere in it goes. */
export function setTeamRoleModelAt(
  team: AgentTeam,
  role: AgentTeamRole,
  index: number,
  selection: ModelSelection,
): AgentTeam {
  const models = teamRoleModels(team, role);
  if (index < 0 || index >= models.length) return team;
  return withRoleModels(
    team,
    role,
    models.flatMap((model, at) =>
      at === index ? [selection] : isSameModel(model, selection) ? [] : [model],
    ),
  );
}

/** Sets the first choice; null takes the role's models away. Instructions stay with a change. */
export function setTeamRoleModel(
  team: AgentTeam,
  role: AgentTeamRole,
  modelSelection: ModelSelection | null,
): AgentTeam {
  if (modelSelection === null) return withMember(team, role, undefined);
  return team.roles[role] === undefined
    ? withRoleModels(team, role, [modelSelection])
    : setTeamRoleModelAt(team, role, 0, modelSelection);
}

/** Adds a model to try last, unless the role has none yet, has it already or is full. */
export function addTeamRoleBackup(
  team: AgentTeam,
  role: AgentTeamRole,
  selection: ModelSelection,
): AgentTeam {
  const models = teamRoleModels(team, role);
  return models.length === 0 ||
    models.length > MAX_TEAM_BACKUPS ||
    models.some((model) => isSameModel(model, selection))
    ? team
    : withRoleModels(team, role, [...models, selection]);
}

/** Removing the first choice promotes the next; removing the only model empties the role. */
export function removeTeamRoleModel(
  team: AgentTeam,
  role: AgentTeamRole,
  index: number,
): AgentTeam {
  const models = teamRoleModels(team, role);
  if (index < 0 || index >= models.length) return team;
  return withRoleModels(
    team,
    role,
    models.filter((_, at) => at !== index),
  );
}

/** Moves a model in the order; whichever ends up first is the first choice. */
export function moveTeamRoleModel(
  team: AgentTeam,
  role: AgentTeamRole,
  from: number,
  to: number,
): AgentTeam {
  const models = teamRoleModels(team, role);
  const moved = models[from];
  if (moved === undefined || from === to || to < 0 || to >= models.length) return team;
  const next = models.filter((_, at) => at !== from);
  next.splice(to, 0, moved);
  return withRoleModels(team, role, next);
}

/** Empty text removes them. A role without a model has none. */
export function setTeamRoleInstructions(
  team: AgentTeam,
  role: AgentTeamRole,
  text: string,
): AgentTeam {
  const member = team.roles[role];
  if (member === undefined) return team;
  const { instructions: _previous, ...rest } = member;
  const instructions = text.trim();
  return withMember(team, role, instructions === "" ? rest : { ...rest, instructions });
}

// The brief.

/**
 * The server's limits (AgentTeamBriefContent), counted as JavaScript counts.
 *
 * @public
 */
export const TEAM_BRIEF_LIMITS = {
  goal: 1_000,
  checks: 20,
  check: 500,
  limits: 2_000,
  plan: 8_000,
} as const;

/** A brief as its text fields have it, with one check a line. */
export interface TeamBriefTexts {
  readonly goal: string;
  readonly checks: string;
  readonly limits: string;
  readonly plan: string;
}

type BriefContent = Pick<AgentTeamBrief, "goal" | "doneWhen" | "limits" | "plan">;

export function teamBriefTexts(brief: BriefContent): TeamBriefTexts {
  return {
    goal: brief.goal,
    checks: brief.doneWhen.join("\n"),
    limits: brief.limits ?? "",
    plan: brief.plan ?? "",
  };
}

const trimmedTexts = (texts: TeamBriefTexts): TeamBriefTexts => ({
  goal: texts.goal.trim(),
  checks: texts.checks.trim(),
  limits: texts.limits.trim(),
  plan: texts.plan.trim(),
});

/** Whether the texts differ from the brief by more than outer space. */
export function teamBriefChanged(texts: TeamBriefTexts, was: BriefContent): boolean {
  const next = trimmedTexts(texts);
  const previous = trimmedTexts(teamBriefTexts(was));
  return (
    next.goal !== previous.goal ||
    next.checks !== previous.checks ||
    next.limits !== previous.limits ||
    next.plan !== previous.plan
  );
}

// Untouched checks stay as they are in the brief, where one may have more than a line.
function doneWhen(texts: TeamBriefTexts, was: BriefContent): ReadonlyArray<string> {
  if (texts.checks.trim() === teamBriefTexts(was).checks.trim()) return was.doneWhen;
  return texts.checks
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line !== "");
}

/** Why the server would not take this edit, or null. */
export function teamBriefProblem(
  texts: TeamBriefTexts,
  was: BriefContent,
  resolve: MFunctionType = mFallback,
): string | null {
  const { goal, limits, plan } = trimmedTexts(texts);
  const checks = doneWhen(texts, was);
  const max = TEAM_BRIEF_LIMITS;
  if (goal === "") return resolve(msg("Write a goal."));
  if (goal.length > max.goal) {
    return resolve(msg("The goal can have at most {limit} characters."), { limit: max.goal });
  }
  if (checks.length === 0) return resolve(msg("Add at least one check."));
  if (checks.length > max.checks) {
    return resolve(msg("There can be at most {limit} checks."), { limit: max.checks });
  }
  if (checks.some((check) => check.length > max.check)) {
    return resolve(msg("A check can have at most {limit} characters."), { limit: max.check });
  }
  if (limits.length > max.limits) {
    return resolve(msg("The limits can have at most {limit} characters."), { limit: max.limits });
  }
  if (plan === "") return resolve(msg("Write a plan."));
  if (plan.length > max.plan) {
    return resolve(msg("The plan can have at most {limit} characters."), { limit: max.plan });
  }
  return null;
}

/** An edited brief as `answerTeamBrief` takes it, without empty parts. */
export function teamBriefEdit(texts: TeamBriefTexts, was: BriefContent): AgentTeamBriefContent {
  const { goal, limits, plan } = trimmedTexts(texts);
  return {
    goal,
    doneWhen: doneWhen(texts, was),
    plan,
    ...(limits === "" ? {} : { limits }),
  };
}

/** Whether a request is the question that backs the brief's card. */
export function isTeamPlanRequest(
  brief: Pick<AgentTeamBrief, "pendingApprovalRequestId"> | null | undefined,
  requestId: string,
): boolean {
  return brief?.pendingApprovalRequestId === requestId;
}

export type TeamPlanStatus = "waiting" | "approved" | "changes_requested" | "not_approved";

/**
 * Where the approval of a team's plan stands, by the server's rules; null with no brief or a
 * team that does not ask.
 */
export function teamPlanStatus(
  thread: Pick<OrchestrationV2ThreadProjection, "runs" | "runtimeRequests"> & {
    readonly thread: Pick<OrchestrationV2ThreadProjection["thread"], "agentTeamId" | "teamBrief">;
    readonly turnItems: ThreadStructure["turnItems"];
  },
  team: Pick<AgentTeam, "planApproval"> | undefined,
): TeamPlanStatus | null {
  const brief = thread.thread.teamBrief;
  if (brief == null || team?.planApproval !== true) return null;
  const rolledBack = (runId: string) =>
    thread.runs.some((run) => run.id === runId && run.status === "rolled_back");
  const decision = brief.decision;
  const decided =
    decision !== undefined &&
    decision.revisionId === brief.revisionId &&
    decision.teamId === thread.thread.agentTeamId;
  if (
    decided &&
    decision.status === "approved" &&
    !(decision.afterRunId !== null && rolledBack(decision.afterRunId))
  ) {
    return "approved";
  }
  const requestId = brief.pendingApprovalRequestId;
  if (
    requestId !== undefined &&
    thread.runtimeRequests.some(
      (request) => request.id === requestId && request.status === "pending",
    )
  ) {
    // A question that was rewound past no longer waits.
    const asked = thread.turnItems.find(
      (item) => item.type === "user_input_request" && item.requestId === requestId && item.runId,
    );
    if (!asked?.runId || !rolledBack(asked.runId)) return "waiting";
  }
  return decided && decision.status === "changes_requested" ? "changes_requested" : "not_approved";
}

const PLAN_STATUS_TEXT = {
  waiting: msg("Waiting for you"),
  approved: msg("Approved"),
  changes_requested: msg("You asked for changes"),
  not_approved: msg("Not approved"),
} satisfies Record<TeamPlanStatus, string>;

export function teamPlanStatusText(
  status: TeamPlanStatus,
  resolve: MFunctionType = mFallback,
): string {
  return resolve(PLAN_STATUS_TEXT[status]);
}

// Steps, rounds and verdicts.

const STEP_STATE_TEXT: Readonly<Record<string, string>> = {
  todo: msg("to do", { $context: "state of a team step" }),
  running: msg("running", { $context: "state of a team step" }),
  done: msg("done", { $context: "state of a team step" }),
  skipped: msg("skipped", { $context: "state of a team step" }),
};

/** The word for a step's state; a newer server's state as it is. */
export function teamStepStateText(state: string, resolve: MFunctionType = mFallback): string {
  const text = STEP_STATE_TEXT[state];
  return text === undefined ? state : resolve(text);
}

/** What to say when the lead may not fix any more after a failed review. */
export function teamRoundsText(limit: number, resolve: MFunctionType = mFallback): string {
  if (limit === 0) {
    return resolve(msg("This team allows no fix after a failed review. Reply to let it go on."));
  }
  if (limit === 1) return resolve(msg("The lead used its one fix round. Reply to let it go on."));
  return resolve(msg("The lead used its {limit} fix rounds. Reply to let it go on."), { limit });
}

const VERDICT_TEXT: Readonly<Record<string, string>> = {
  pass: msg("Pass", { $context: "review verdict" }),
  fail: msg("Fail", { $context: "review verdict" }),
  not_verified: msg("Not verified"),
  missing: msg("No verdict"),
};

/** A finished review's outcome; null for one this build does not know, which shows nothing. */
export function teamVerdictText(
  outcome: string,
  resolve: MFunctionType = mFallback,
): string | null {
  const text = VERDICT_TEXT[outcome];
  return text === undefined ? null : resolve(text);
}

/** The status of one check in a verdict. "missing" is only an outcome. */
export function teamCheckStatusText(status: string, resolve: MFunctionType = mFallback): string {
  return status === "missing" ? status : (teamVerdictText(status, resolve) ?? status);
}

export interface TeamChildTask {
  readonly role: string;
  readonly modelSelection: ModelSelection | undefined;
  /** The newest verdict there is, with the task that gave it. */
  readonly verdict: OrchestrationV2Subagent["reviewVerdict"];
  readonly verdictTaskId: OrchestrationV2Subagent["id"] | undefined;
}

/**
 * What a child thread does for its parent's team, null for none. Its role is that of the first
 * task it was given; its own model, when known, wins over its tasks'.
 */
export function teamChildTask(
  tasks: ReadonlyArray<OrchestrationV2Subagent>,
  child: { readonly id: ThreadId; readonly modelSelection?: ModelSelection | undefined },
): TeamChildTask | null {
  const own = tasks.filter(
    (task) => task.origin === "app_owned" && task.childThreadId === child.id,
  );
  const role = own[0]?.role;
  if (!role) return null;
  const judged = own.findLast((task) => task.reviewVerdict !== undefined);
  return {
    role,
    modelSelection:
      child.modelSelection ??
      own.findLast((task) => task.modelSelection !== undefined)?.modelSelection,
    verdict: judged?.reviewVerdict,
    verdictTaskId: judged?.id,
  };
}

// Progress.

/**
 * Changes when the server's answer to `getTeamProgress` may. It holds only what the server's
 * rules read, so streamed text leaves it alone (teamKey in teamprogress.go).
 */
export function teamProgressKey(input: {
  readonly thread: Pick<
    ThreadStructure,
    "thread" | "runs" | "messages" | "runtimeRequests" | "subagents"
  >;
  readonly team: AgentTeam | undefined;
  readonly hasThread: (threadId: ThreadId) => boolean;
}): string {
  const { thread, runs, messages, runtimeRequests, subagents } = input.thread;
  const decision = thread.teamBrief?.decision;
  return JSON.stringify([
    thread.agentTeamId,
    thread.archivedAt,
    input.team,
    thread.teamSkips,
    decision && [
      decision.revisionId,
      decision.status,
      decision.teamId,
      decision.afterRunId,
      decision.decidedAt,
    ],
    runs.map((run) => [run.id, run.status]),
    [messages.length, messages.at(-1)?.id],
    // An answer lets a lead out of rounds go on.
    runtimeRequests
      .filter((request) => request.kind === "user_input")
      .map((request) => [request.id, request.status]),
    subagents
      .filter((task) => task.origin === "app_owned")
      .map((task) => [
        task.id,
        task.status,
        task.completedAt,
        task.reviewVerdict?.outcome,
        // A deleted child's task no longer counts as running.
        isActiveSubagentStatus(task.status) &&
          task.childThreadId !== null &&
          !input.hasThread(task.childThreadId),
      ]),
  ]);
}
