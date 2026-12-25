/**
 * The rules an agent team's work follows beyond the brief: Fixed order, the limit on new writing
 * tasks after a failed review, and reviews waiting for writers. They take stored rows only, so a
 * restart changes nothing, and answer with the text of a refusal or undefined.
 */
import {
  type AgentTeam,
  type AgentTeamStepSkip,
  type NodeId,
  type OrchestrationV2AppThread,
  type OrchestrationV2Run,
  type OrchestrationV2Subagent,
  type OrchestrationV2TeamProgress,
  type OrchestrationV2TeamStepState,
  type RunId,
  type ThreadId,
  isOrchestrationV2WorkActive,
} from "@t3tools/contracts";
import * as Effect from "effect/Effect";

import { isProviderCommand } from "./runOutput.ts";

export const TEAM_STEP_SKIP_ONLY_USER_ERROR = "Only the user can skip a step.";

export interface TeamFlowTask {
  readonly id: NodeId;
  readonly runId: string | null;
  readonly childThreadId: ThreadId | null;
  readonly role: string | undefined;
  /** What it was delegated with. Missing on older rows and remote tasks. */
  readonly access: string | undefined;
  readonly remote: boolean;
  /** It was given the brief. A follow-up to its child was not. */
  readonly briefed: boolean;
  readonly createdBy: string;
  readonly status: OrchestrationV2Subagent["status"];
  readonly startedAt: number | null;
  readonly completedAt: number | null;
  readonly reviewOutcome: string | undefined;
}

export interface TeamFlowHistory {
  /** Only runs that were rewound, or that may not have started. */
  readonly runs: ReadonlyArray<{
    readonly id: RunId;
    readonly status: OrchestrationV2Run["status"];
    readonly startedAt: number | null;
  }>;
  /**
   * What the user wrote in the thread. A decision, on a plan or to a question the lead's turn waits
   * on, lets work go on but asks for nothing new.
   */
  readonly messages: ReadonlyArray<{
    readonly runId: string | null;
    readonly createdAt: number;
    readonly decision: boolean;
    /** The text of a message that may be a command. */
    readonly commandText: string | undefined;
    readonly attachments: number;
  }>;
}

type TeamFlowThread = Pick<OrchestrationV2AppThread, "agentTeamId" | "teamBrief" | "teamSkips">;

export interface TeamFlowRequest {
  readonly team: AgentTeam;
  readonly thread: TeamFlowThread;
  readonly tasks: ReadonlyArray<TeamFlowTask>;
  readonly role: string | undefined;
  readonly writable: boolean;
}

const READ_ONLY_ROLES = new Set(["research", "plan", "review", "advisor"]);

// A task on another machine cannot be held to reading, whatever its role.
const canWrite = (task: TeamFlowTask): boolean =>
  task.remote ||
  (task.access === undefined
    ? task.role === undefined || !READ_ONLY_ROLES.has(task.role)
    : task.access === "write");

const isFailedReview = (task: TeamFlowTask): boolean =>
  task.role === "review" &&
  task.status === "completed" &&
  (task.reviewOutcome === "fail" || task.reviewOutcome === "not_verified");

const satisfiesStep = (task: TeamFlowTask, step: string): boolean =>
  task.role === step &&
  task.status === "completed" &&
  (step !== "review" ||
    task.reviewOutcome === "pass" ||
    task.reviewOutcome === "not_verified" ||
    // From before verdicts, or remote. A follow-up has an access and no verdict: not a review.
    (task.reviewOutcome === undefined && task.access === undefined));

/** A Fixed team's steps: those in its order whose role it has set up. */
const teamSteps = (team: AgentTeam): ReadonlyArray<string> =>
  team.steps.filter((step) => team.roles[step] !== undefined);

function stepsBefore({
  team,
  role,
  writable,
}: Pick<TeamFlowRequest, "team" | "role" | "writable">): ReadonlyArray<string> {
  if (team.flow !== "fixed") return [];
  // Placed by the whole order: a role that is not set up can still be asked for.
  const own = team.steps.findIndex((step) => step === role);
  if (own < 0 && (!writable || role === "advisor")) return [];
  const place = own < 0 ? Math.max(0, team.steps.indexOf("implementation")) : own;
  return team.steps.slice(0, place).filter((step) => team.roles[step] !== undefined);
}

function rolledBackRunIds(history: TeamFlowHistory): ReadonlySet<string> {
  return new Set(history.runs.filter((run) => run.status === "rolled_back").map((run) => run.id));
}

const inHistory = (tasks: ReadonlyArray<TeamFlowTask>, rolledBack: ReadonlySet<string>) =>
  tasks.filter((task) => task.runId === null || !rolledBack.has(task.runId));

/** When the user wrote what their lead has been given. */
function userMessageTimes(history: TeamFlowHistory): ReadonlyArray<number> {
  const rolledBack = rolledBackRunIds(history);
  // Still queued, or taken back out of the queue.
  const undelivered = new Set<string>(
    history.runs
      .filter(
        (run) => run.status === "queued" || (run.status === "cancelled" && run.startedAt === null),
      )
      .map((run) => run.id),
  );
  return history.messages
    .filter(
      (message) =>
        !message.decision &&
        (message.runId === null ||
          (!rolledBack.has(message.runId) && !undelivered.has(message.runId))) &&
        !(
          message.commandText !== undefined &&
          isProviderCommand({
            text: message.commandText,
            attachments: Array.from({ length: message.attachments }),
          })
        ),
    )
    .map((message) => message.createdAt);
}

const skipTime = (skip: AgentTeamStepSkip): number => Date.parse(skip.skippedAt);

export interface TeamPiece {
  readonly done: ReadonlySet<string>;
  /** The done steps the user skipped and nobody did. */
  readonly skipped: ReadonlySet<string>;
  /** Tasks started before this belong to an earlier piece. */
  readonly startedAt: number;
  /** The user's skips after this count for the piece. */
  readonly skipAfter: number;
  /** When its last step was done or skipped. A later skip is for the next piece. */
  readonly finishedAt: number | null;
}

/**
 * The current piece of work. A piece ends once every step is done or skipped, and the user's next
 * message starts another, which earlier tasks do not count towards.
 */
export function currentTeamPiece(
  input: Pick<TeamFlowRequest, "team" | "thread" | "tasks">,
  history: TeamFlowHistory,
): TeamPiece {
  const rolledBack = rolledBackRunIds(history);
  const steps = teamSteps(input.team);
  const tasks = inHistory(input.tasks, rolledBack);
  const skips = (input.thread.teamSkips ?? []).filter(
    (skip) =>
      skip.teamId === input.thread.agentTeamId &&
      (skip.afterRunId === null || !rolledBack.has(skip.afterRunId)),
  );
  const messages = userMessageTimes(history);
  const firstMessageAfter = (time: number) =>
    Math.min(...messages.filter((message) => message > time));
  let start = -Infinity;
  let skipAfter = -Infinity;
  for (;;) {
    const done = new Set<string>();
    const skipped = new Set<string>();
    let end = -Infinity;
    let worked = false;
    for (const step of steps) {
      const taskTimes = tasks
        .filter((task) => (task.startedAt ?? 0) >= start && satisfiesStep(task, step))
        .map((task) => task.completedAt ?? task.startedAt ?? 0);
      const skipTimes = skips
        .filter((skip) => skip.step === step && skipTime(skip) > skipAfter)
        .map(skipTime);
      if (taskTimes.length + skipTimes.length === 0) continue;
      done.add(step);
      if (taskTimes.length === 0) skipped.add(step);
      worked ||= taskTimes.length > 0;
      end = Math.max(end, Math.min(...taskTimes, ...skipTimes));
    }
    if (steps.length === 0 || done.size < steps.length) {
      return { done, skipped, startedAt: start, skipAfter, finishedAt: null };
    }
    // Skipping every step is for the message that follows, not the end of a piece.
    const asked = worked ? end : firstMessageAfter(end);
    if (asked === Infinity) {
      return { done, skipped, startedAt: start, skipAfter, finishedAt: null };
    }
    const finishedAt = Math.max(start, end, asked);
    const next = firstMessageAfter(finishedAt);
    if (next === Infinity) return { done, skipped, startedAt: start, skipAfter, finishedAt };
    start = next;
    skipAfter = finishedAt;
  }
}

const mayBeSkipped = ({ team, thread, role }: TeamFlowRequest): boolean =>
  team.flow === "fixed" && (thread.teamSkips ?? []).some((skip) => skip.step === role);

function orderRefusal(input: TeamFlowRequest, history: TeamFlowHistory): string | undefined {
  const before = stepsBefore(input);
  if (before.length === 0 && !mayBeSkipped(input)) return undefined;
  const { done, skipped } = currentTeamPiece(input, history);
  // How the lead learns of the skip.
  if (input.role !== undefined && skipped.has(input.role)) {
    return `The user skipped the "${input.role}" step for this work. Go on without it, and hand out the next step if there is one.`;
  }
  const missing = before.filter((step) => !done.has(step));
  if (missing.length === 0) return undefined;
  const held =
    input.role !== undefined && teamSteps(input.team).some((step) => step === input.role)
      ? `the "${input.role}" role`
      : "a task that can change files";
  return `This team follows its steps in order, and ${held} waits for: ${missing.join(", ")}. Delegate the "${missing[0]}" role and wait for it to succeed first, or ask the user to skip that step.`;
}

/**
 * After a failed review, the writing tasks the lead may still start before the user steps in. A
 * passed review, a message from the user or their decision on the plan starts the count over.
 * Undefined while no failed review counts.
 */
function teamRounds(
  input: Pick<TeamFlowRequest, "team" | "thread" | "tasks">,
  history: TeamFlowHistory,
): { readonly used: number; readonly limit: number; readonly waiting: boolean } | undefined {
  const rolledBack = rolledBackRunIds(history);
  const tasks = inHistory(input.tasks, rolledBack);
  const decision = input.thread.teamBrief?.decision;
  const reset = Math.max(
    -Infinity,
    ...userMessageTimes(history),
    ...history.messages
      .filter(
        (message) => message.decision && !(message.runId !== null && rolledBack.has(message.runId)),
      )
      .map((message) => message.createdAt),
    // Kept too: a plan answer's run can be rewound while the decision still stands.
    ...(decision === undefined ||
    (decision.afterRunId !== null && rolledBack.has(decision.afterRunId))
      ? []
      : [Date.parse(decision.decidedAt)]),
    ...tasks
      .filter(
        (task) =>
          task.role === "review" && task.status === "completed" && task.reviewOutcome === "pass",
      )
      .map((task) => task.completedAt ?? 0),
  );
  const failed = tasks.filter((task) => isFailedReview(task) && (task.completedAt ?? 0) >= reset);
  if (failed.length === 0) return undefined;
  // From the review's start: its verdict can be read just before its task is stored as ended.
  const from = Math.max(reset, Math.min(...failed.map((task) => task.startedAt ?? 0)));
  const started = tasks.filter(
    (task) => canWrite(task) && task.createdBy === "agent" && (task.startedAt ?? 0) >= from,
  ).length;
  const limit = input.team.maxReviewRounds;
  return { used: started, limit, waiting: started >= limit };
}

function teamRoundRefusal(input: TeamFlowRequest, history: TeamFlowHistory): string | undefined {
  if (!input.writable) return undefined;
  const rounds = teamRounds(input, history);
  if (!rounds?.waiting) return undefined;
  const { used: started, limit } = rounds;
  return `A review failed, and this team allows ${limit === 0 ? "no" : `at most ${limit}`} further ${limit === 1 ? "task" : "tasks"} that can change files before the user steps in (${started} started). Do not start another. Tell the user what the review found and ask how to go on; their reply lets you hand out work again. Read-only roles can still run.`;
}

/** Why the lead may not start this task, by the round limit or else by the steps' order. */
export const teamDelegationRefusal = (
  input: TeamFlowRequest,
  history: TeamFlowHistory,
): string | undefined => teamRoundRefusal(input, history) ?? orderRefusal(input, history);

const roundsNeedHistory = (input: TeamFlowRequest): boolean =>
  input.writable && input.tasks.some(isFailedReview);

/** `teamDelegationRefusal`, reading the history only when the case needs it. */
export const loadTeamDelegationRefusal = <E, R>(
  input: TeamFlowRequest,
  history: Effect.Effect<TeamFlowHistory, E, R>,
): Effect.Effect<string | undefined, E, R> =>
  stepsBefore(input).length === 0 && !mayBeSkipped(input) && !roundsNeedHistory(input)
    ? Effect.undefined
    : Effect.map(history, (rows) => teamDelegationRefusal(input, rows));

export const teamReviewWaitsRefusal = (writer: {
  readonly id: NodeId;
  readonly title: string;
}): string =>
  `A review waits until no child that can write is running (currently running: "${writer.title}", task ${writer.id}). Wait for it to finish or cancel it, then ask for the review again.`;

export function teamStepSkipRefusal(team: AgentTeam | undefined, step: string): string | undefined {
  if (team === undefined) return "This thread does not lead an agent team, so it has no steps.";
  if (team.flow !== "fixed") return "This team runs in Auto, which has no steps to skip.";
  const steps = teamSteps(team);
  return steps.some((candidate) => candidate === step)
    ? undefined
    : `This team has no "${step}" step. Its steps are: ${steps.join(", ") || "none"}.`;
}

/**
 * What the user setting a step's skip changes: the stored skips that stay, and whether one is added.
 * Undefined when nothing changes. `piece` is undefined once the thread has no team.
 */
export function teamStepSkipChange(
  input: {
    readonly thread: TeamFlowThread;
    readonly piece: TeamPiece | undefined;
    readonly step: string;
    readonly skipped: boolean;
  },
  history: TeamFlowHistory,
): { readonly kept: ReadonlyArray<AgentTeamStepSkip>; readonly add: boolean } | undefined {
  const { thread, piece, step, skipped } = input;
  const stored = thread.teamSkips ?? [];
  // Skips of earlier pieces stay: they are part of where one piece ended.
  const skippedSince = (time: number | null | undefined) =>
    stored.filter((skip) => skip.step === step && skipTime(skip) > (time ?? -Infinity));
  const upcoming = skippedSince(piece?.finishedAt ?? piece?.skipAfter);
  const current = skipped || upcoming.length > 0 ? upcoming : skippedSince(piece?.skipAfter);
  const kept = stored.filter((skip) => !current.includes(skip));
  if (!skipped) return kept.length === stored.length ? undefined : { kept, add: false };
  const rolledBack = rolledBackRunIds(history);
  const inForce = current.some(
    (skip) =>
      skip.teamId === thread.agentTeamId &&
      (skip.afterRunId === null || !rolledBack.has(skip.afterRunId)),
  );
  return inForce ? undefined : { kept, add: true };
}

interface TeamProgressRequest extends Pick<TeamFlowRequest, "team" | "thread" | "tasks"> {
  /** An archived thread takes no skips. */
  readonly archived: boolean;
  /** Deleted children: their tasks never settle. */
  readonly deletedChildren: ReadonlySet<ThreadId>;
}

/** Where a team's work stands, for a client to show. */
export function teamProgress(
  input: TeamProgressRequest,
  history: TeamFlowHistory,
): OrchestrationV2TeamProgress {
  const rounds = teamRounds(input, history) ?? null;
  if (input.team.flow !== "fixed") return { steps: [], rounds };
  const piece = currentTeamPiece(input, history);
  const tasks = inHistory(input.tasks, rolledBackRunIds(history));
  const steps = teamSteps(input.team).map((step) => {
    const changes = (skipped: boolean) =>
      !input.archived &&
      teamStepSkipChange({ thread: input.thread, piece, step, skipped }, history) !== undefined;
    // A finished piece shows as it ended, except for a skip already waiting for the next one.
    const skippedNext =
      piece.finishedAt !== null &&
      teamStepSkipChange({ thread: input.thread, piece, step, skipped: true }, history) ===
        undefined;
    const state: OrchestrationV2TeamStepState =
      skippedNext || piece.skipped.has(step)
        ? "skipped"
        : piece.done.has(step)
          ? "done"
          : tasks.some(
                (task) =>
                  task.role === step &&
                  // A follow-up to a reviewer is a conversation, and no review.
                  (step !== "review" || task.briefed || task.access === undefined) &&
                  isOrchestrationV2WorkActive(task.status) &&
                  (task.startedAt ?? 0) >= piece.startedAt &&
                  !(task.childThreadId !== null && input.deletedChildren.has(task.childThreadId)),
              )
            ? "running"
            : "todo";
    return {
      step,
      state,
      // Not offered on a finished piece: the step would look done and the skip be for later.
      canSkip: (state === "todo" || state === "running") && changes(true),
      canUndo: state === "skipped" && changes(false),
    };
  });
  return { steps, rounds };
}

/** `teamProgress`, reading the history only when there is something to show. */
export const loadTeamProgress = <E, R>(
  input: TeamProgressRequest,
  history: Effect.Effect<TeamFlowHistory, E, R>,
): Effect.Effect<OrchestrationV2TeamProgress, E, R> =>
  input.team.flow !== "fixed" && !input.tasks.some(isFailedReview)
    ? Effect.succeed({ steps: [], rounds: null })
    : Effect.map(history, (rows) => teamProgress(input, rows));
