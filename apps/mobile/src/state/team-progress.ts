import { scopeThreadRef } from "@t3tools/client-runtime/environment";
import { supportsAgentTeams, type TeamChildTask } from "@t3tools/client-runtime/state/agent-teams";
import { createTeamProgressAtoms } from "@t3tools/client-runtime/state/orchestration";
import {
  isAtomCommandInterrupted,
  squashAtomCommandFailure,
  type AtomCommandResult,
} from "@t3tools/client-runtime/state/runtime";
import type {
  EnvironmentId,
  OrchestrationV2Subagent,
  OrchestrationV2TeamProgress,
  ScopedThreadRef,
  ThreadId,
} from "@t3tools/contracts";
import * as Option from "effect/Option";
import { AsyncResult, Atom } from "effect/reactivity";

import { connectionAtomRuntime } from "../connection/runtime";
import { scopedThreadKey } from "../lib/scopedEntities";
import { appAtomRegistry } from "./atom-registry";
import { serverEnvironment } from "./server";
import { environmentShell } from "./shell";
import { deriveTeamChildren } from "./team-children";
import { environmentThreadDetails, environmentThreads } from "./threads";

export const teamProgressAtom = createTeamProgressAtoms(connectionAtomRuntime, {
  thread: (environmentId, threadId) =>
    environmentThreadDetails.quietThreadAtom(scopeThreadRef(environmentId, threadId)),
  serverConfig: serverEnvironment.configValueAtom,
  shellState: environmentShell.stateValueAtom,
});

const NO_TEAM_CHILDREN: ReadonlyMap<ThreadId, TeamChildTask> = new Map();

const teamChildrenFamily = Atom.family((key: string) => {
  const [environmentId, threadId] = JSON.parse(key) as [EnvironmentId, ThreadId];
  let subagents: ReadonlyArray<OrchestrationV2Subagent> | undefined;
  let hasTeam = false;
  let children = NO_TEAM_CHILDREN;
  return Atom.make((get) => {
    const projection = get(
      environmentThreadDetails.quietThreadAtom(scopeThreadRef(environmentId, threadId)),
    )?.projection;
    if (
      projection === undefined ||
      !supportsAgentTeams(get(serverEnvironment.configValueAtom(environmentId)))
    ) {
      return NO_TEAM_CHILDREN;
    }
    const teamed = projection.thread.agentTeamId != null;
    if (projection.subagents !== subagents || teamed !== hasTeam) {
      subagents = projection.subagents;
      hasTeam = teamed;
      children = deriveTeamChildren(subagents, teamed);
    }
    return children;
  }).pipe(Atom.setIdleTTL(0), Atom.withLabel(`mobile:team-children:${key}`));
});

/** The team tasks among a thread's children, from what the open thread already holds. */
export const teamChildrenAtom = (ref: ScopedThreadRef) =>
  teamChildrenFamily(JSON.stringify([ref.environmentId, ref.threadId]));

/**
 * A thread's task in its parent's team, only if the parent is already loaded: a worker's screen
 * must not open a live subscription to it. Undefined when unknown, null when it is no worker.
 */
export function loadedTeamChild(
  parent: ScopedThreadRef,
  childThreadId: ThreadId,
): TeamChildTask | null | undefined {
  const atom = environmentThreads.stateAtom(parent.environmentId, parent.threadId);
  if (!appAtomRegistry.getNodes().has(atom)) return undefined;
  const state = Option.getOrUndefined(AsyncResult.value(appAtomRegistry.get(atom)));
  const projection = state && Option.getOrUndefined(state.data);
  if (!projection) return undefined;
  const children = deriveTeamChildren(projection.subagents, projection.thread.agentTeamId != null);
  return children.get(childThreadId) ?? null;
}

export interface TeamStepChange {
  readonly skipped: boolean;
  /** The progress on screen when the user asked. */
  readonly before: OrchestrationV2TeamProgress;
  /** True until the server answers. */
  readonly pending: boolean;
}

export interface TeamStepChanges {
  readonly steps: Readonly<Record<string, TeamStepChange>>;
  /** Why the server refused the last change, with what was asked. */
  readonly refusal: { readonly skipped: boolean; readonly reason: string } | null;
}

const NO_STEP_CHANGES: TeamStepChanges = { steps: {}, refusal: null };

export const teamStepChangesAtom = Atom.family((threadKey: string) =>
  Atom.make(NO_STEP_CHANGES).pipe(
    Atom.keepAlive,
    Atom.withLabel(`mobile:team-step-changes:${threadKey}`),
  ),
);

/** Whether a step still waits to show what was asked of it. */
export function isTeamStepChanging(
  change: TeamStepChange | undefined,
  step: OrchestrationV2TeamProgress["steps"][number],
  progress: OrchestrationV2TeamProgress,
): boolean {
  if (change === undefined) return false;
  if (change.pending) return true;
  return change.before === progress && (step.state === "skipped") !== change.skipped;
}

/** Sends one skip or undo. A refusal ends the change and keeps the server's reason. */
export async function sendTeamStepSkip(input: {
  readonly environmentId: EnvironmentId;
  readonly threadId: ThreadId;
  readonly step: string;
  readonly skipped: boolean;
  readonly progress: OrchestrationV2TeamProgress;
  readonly send: () => Promise<AtomCommandResult<unknown, unknown>>;
  readonly describeError: (error: unknown) => string;
}): Promise<void> {
  const { skipped, step } = input;
  const atom = teamStepChangesAtom(scopedThreadKey(input.environmentId, input.threadId));
  if (appAtomRegistry.get(atom).steps[step]?.pending === true) return;
  const change = { skipped, before: input.progress, pending: true };
  const current = appAtomRegistry.get(atom);
  appAtomRegistry.set(atom, { steps: { ...current.steps, [step]: change }, refusal: null });
  const result = await input.send();
  const latest = appAtomRegistry.get(atom);
  if (result._tag === "Success") {
    appAtomRegistry.set(atom, {
      ...latest,
      steps: { ...latest.steps, [step]: { ...change, pending: false } },
    });
    return;
  }
  const { [step]: _refused, ...steps } = latest.steps;
  appAtomRegistry.set(atom, {
    steps,
    refusal: isAtomCommandInterrupted(result)
      ? null
      : { skipped, reason: input.describeError(squashAtomCommandFailure(result)) },
  });
}
