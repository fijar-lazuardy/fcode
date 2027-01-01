import {
  type ModelSelection,
  OrchestratorMcpFailure,
  type OrchestratorMcpDelegateTaskInput,
  type OrchestratorMcpInteractionMode,
  type OrchestratorMcpRuntimeMode,
  type ProviderDriverKind,
  type ProviderInteractionMode,
  type RuntimeMode,
} from "@t3tools/contracts";
import { subagentThreadTitle } from "@t3tools/provider-core/server/subagentProjection";
import * as Effect from "effect/Effect";

import type { TeamAssignment } from "./delegatedTaskTeam.ts";

/** How much a runtime mode allows, narrowest first. */
export function runtimeModeRank(mode: RuntimeMode): number {
  switch (mode) {
    case "approval-required":
      return 0;
    case "auto-accept-edits":
      return 1;
    case "auto":
      return 2;
    case "full-access":
      return 3;
  }
}

/** How much an interaction mode allows: plan, then default. */
export function interactionModeRank(mode: ProviderInteractionMode): number {
  return mode === "plan" ? 0 : 1;
}

/**
 * The mode a child runs at: the one asked for, never broader than its parent's.
 * An inherited mode the target provider does not offer steps down to the
 * broadest one it does; an explicitly requested one is refused instead.
 */
export function resolveRuntimeMode(
  parentMode: RuntimeMode,
  requested: OrchestratorMcpRuntimeMode | undefined,
  target?: {
    readonly modelSelection: ModelSelection;
    readonly supportedRuntimeModes: ReadonlyArray<RuntimeMode> | undefined;
  },
): Effect.Effect<RuntimeMode, OrchestratorMcpFailure> {
  const inherited = requested === undefined || requested === "inherit";
  const resolved = inherited ? parentMode : requested;
  if (runtimeModeRank(resolved) > runtimeModeRank(parentMode)) {
    return Effect.fail(
      new OrchestratorMcpFailure({
        code: "runtime_mode_escalation_denied",
        message: `Child runtime mode ${resolved} is broader than parent mode ${parentMode}.`,
      }),
    );
  }
  const supported = target?.supportedRuntimeModes;
  if (supported === undefined || supported.length === 0 || supported.includes(resolved)) {
    return Effect.succeed(resolved);
  }
  if (!inherited) {
    return Effect.fail(
      new OrchestratorMcpFailure({
        code: "invalid_request",
        message: `Provider ${target?.modelSelection.instanceId} does not offer runtime mode ${resolved}, so it would run as approval-required. Use one of: ${supported.join(", ")}.`,
      }),
    );
  }
  return Effect.succeed(
    supported
      .filter((mode) => runtimeModeRank(mode) <= runtimeModeRank(resolved))
      .toSorted((left, right) => runtimeModeRank(right) - runtimeModeRank(left))[0] ??
      "approval-required",
  );
}

/** The same, for interaction modes. */
export function resolveInteractionMode(
  parentMode: ProviderInteractionMode,
  requested: OrchestratorMcpInteractionMode | undefined,
): Effect.Effect<ProviderInteractionMode, OrchestratorMcpFailure> {
  const resolved = requested === undefined || requested === "inherit" ? parentMode : requested;
  return interactionModeRank(resolved) > interactionModeRank(parentMode)
    ? Effect.fail(
        new OrchestratorMcpFailure({
          code: "interaction_mode_escalation_denied",
          message: `Child interaction mode ${resolved} is broader than parent mode ${parentMode}.`,
        }),
      )
    : Effect.succeed(resolved);
}

/** Names a task by its own first line, not by the role text `taskPrompt` puts before it. */
export const taskTitle = (task: string): string =>
  subagentThreadTitle({
    parentTitle: "Delegated task",
    prompt: task.trim().split("\n", 1)[0] ?? "",
    ordinal: 1,
  });

const READ_ONLY_LINE =
  "You have read-only access: change nothing, and give your findings as your answer.";
// Codex reads through its shell, in a sandbox. Elsewhere commands are refused, and Gemini then
// ends its turn without an answer.
const NO_SHELL_LINE =
  "Use your tools for reading and searching files. Shell commands are refused, so do not try them. If you need the output of one, say which.";

/** A prompt written by `taskPrompt`, adjusted for another provider taking the task over. */
export function taskPromptForDriver(prompt: string, driver: ProviderDriverKind): string {
  const base = prompt.replace(`\n\n${NO_SHELL_LINE}`, "");
  return driver === "codex"
    ? base
    : base.replace(READ_ONLY_LINE, `${READ_ONLY_LINE}\n\n${NO_SHELL_LINE}`);
}

/** The task as its child receives it, with the role the caller asked for. */
export function taskPrompt(
  input: OrchestratorMcpDelegateTaskInput,
  assignment?: Pick<TeamAssignment, "access" | "instructions"> & {
    readonly driver: ProviderDriverKind;
  },
): string {
  return [
    input.role === undefined || input.role === "general"
      ? undefined
      : `Act as the ${input.role} sub-agent for this task.`,
    assignment?.access === "read-only" ? READ_ONLY_LINE : undefined,
    assignment?.access === "read-only" && assignment.driver !== "codex" ? NO_SHELL_LINE : undefined,
    assignment?.instructions,
    input.task,
  ]
    .filter((part) => part !== undefined)
    .join("\n\n");
}
