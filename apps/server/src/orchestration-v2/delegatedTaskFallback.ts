import {
  type OrchestrationV2AppThread,
  type OrchestrationV2ModelAttempt,
  type OrchestrationV2Run,
  type OrchestrationV2Subagent,
  type OrchestrationV2TurnItem,
  type RunId,
} from "@t3tools/contracts";
import { latestRootProviderFailure } from "@t3tools/shared/orchestrationV2ThreadError";

/** Marks the internal interrupt of a paused run. Any other interrupt reason is someone stopping it. */
export const MODEL_FALLBACK_INTERRUPT_REASON = "Switching to a backup model.";

export const delegatedTaskFallbackEffectId = (runId: RunId) =>
  `effect:delegated-task-fallback:${runId}`;

const PAUSED_REASON = "usage_limit: The run was paused until its usage limit resets.";
const REASON_LIMIT = 300;

const clip = (text: string) =>
  text.length > REASON_LIMIT ? `${text.slice(0, REASON_LIMIT)}…` : text;

/** A Stop from someone, as opposed to the interrupt that only ends a paused run so it can switch. */
export const isStopRequest = (item: OrchestrationV2TurnItem) =>
  item.type === "run_interrupt_request" && item.message !== MODEL_FALLBACK_INTERRUPT_REASON;

/** Whether the task may still move to another model, whatever its run does. */
export const canSwitchModel = (task: OrchestrationV2Subagent) =>
  task.origin === "app_owned" &&
  task.result === null &&
  task.cancelledRunId === undefined &&
  task.completionDelivery?.state !== "disposed" &&
  (task.fallbackModels?.length ?? 0) > 0;

const PROVIDER_OUTPUT_TYPES: ReadonlySet<OrchestrationV2TurnItem["type"]> = new Set([
  "assistant_message",
  "reasoning",
  "command_execution",
  "file_change",
  "file_search",
  "web_search",
  "dynamic_tool",
  "subagent",
  "todo_list",
  "proposed_plan",
  "compaction",
  "user_input_request",
  "approval_request",
  "secret_request",
  "link_request",
  "feedback_request",
]);

/**
 * A running run still waiting on the usage limit it announced. The notice stays after the provider
 * resumes, so only output after it shows that. Takes the run's notices, requests and output.
 */
export function pausedOnUsageLimit(
  run: OrchestrationV2Run,
  turnItems: ReadonlyArray<OrchestrationV2TurnItem>,
): boolean {
  const items = turnItems.filter((item) => item.runId === run.id);
  const notices = items.filter(
    (item) => item.type === "system_notice" && item.usageLimitPause === true,
  );
  if (run.status !== "running" || notices.length === 0) return false;
  const pausedAt = Math.max(...notices.map((item) => item.ordinal));
  return !items.some(
    (item) =>
      item.type === "run_interrupt_request" ||
      (item.ordinal > pausedAt && PROVIDER_OUTPUT_TYPES.has(item.type)),
  );
}

export const PAUSED_RUN_ITEM_TYPES = [
  "system_notice",
  "run_interrupt_request",
  ...PROVIDER_OUTPUT_TYPES,
] as const;

/**
 * Why a task's ended run hands the task to its next model, or undefined when it does not. Every
 * reader decides with this: whether to hold the task, to switch it, and to recover either.
 */
export function delegatedTaskFallbackReason(
  task: OrchestrationV2Subagent,
  childThread: Pick<OrchestrationV2AppThread, "worktreePath">,
  run: OrchestrationV2Run,
  turnItems: ReadonlyArray<OrchestrationV2TurnItem>,
): string | undefined {
  if (!canSwitchModel(task)) return;
  const interrupts = turnItems.filter(
    (item) => item.type === "run_interrupt_request" && item.runId === run.id,
  );
  if (interrupts.some(isStopRequest)) return;
  // A restart can cancel the run before the internal interrupt settles it.
  if (run.status === "interrupted" || run.status === "cancelled")
    return interrupts.length > 0 ? PAUSED_REASON : undefined;
  if (run.status !== "failed") return;
  // A worktree that could not be set up is not the model's failure, and no model can work without it.
  if (
    run.startedAt === null &&
    run.workspacePreparation?.type === "worktree" &&
    childThread.worktreePath === null
  )
    return;
  const failure = latestRootProviderFailure(run, turnItems);
  if (failure?.class === "permission_error" || failure?.class === "validation_error") return;
  return clip(`${failure?.class ?? "unknown"}: ${failure?.message ?? "The run failed."}`);
}

export const formatModelAttempts = (attempts: ReadonlyArray<OrchestrationV2ModelAttempt>) =>
  attempts
    .map(
      (attempt) =>
        `- ${attempt.providerInstanceId}/${attempt.model} (${attempt.outcome}): ${clip(attempt.reason)}`,
    )
    .join("\n");

/** The models already recorded, plus the current one that just failed. */
export function modelAttemptsWithCurrent(
  task: OrchestrationV2Subagent,
  run: OrchestrationV2Run,
  reason: string,
): ReadonlyArray<OrchestrationV2ModelAttempt> {
  const attempts = task.modelAttempts ?? [];
  const model = task.model ?? run.modelSelection.model;
  return attempts.some(
    (attempt) => attempt.providerInstanceId === task.providerInstanceId && attempt.model === model,
  )
    ? attempts
    : [
        ...attempts,
        { providerInstanceId: task.providerInstanceId, model, outcome: "failed", reason },
      ];
}
