import {
  isListedThreadLineage,
  type OrchestrationV2DomainEvent,
  type OrchestrationV2ThreadShell,
  type RunId,
  type RuntimeRequestId,
  type ThreadId,
} from "@t3tools/contracts";
import { subagentAwaitsUser, turnItemCanChangeUserWait } from "@t3tools/shared/agentAwareness";
import { makeDrainableWorker } from "@t3tools/shared/DrainableWorker";
import {
  backgroundWorkHoldsCompletion,
  monitorHoldsWakeCompletion,
  turnItemUpdateCanEndBackgroundWork,
} from "@t3tools/shared/orchestrationV2PendingBackgroundWork";
import * as Context from "effect/Context";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as FiberSet from "effect/FiberSet";
import * as Layer from "effect/Layer";
import type * as Scope from "effect/Scope";
import * as Stream from "effect/Stream";

import * as Orchestrator from "../orchestration-v2/Orchestrator.ts";
import * as ProjectionStore from "../orchestration-v2/ProjectionStore.ts";
import * as ProjectStore from "../orchestration-v2/ProjectStore.ts";
import { forkParked } from "../serverActivation.ts";
import { readAlertDetails } from "./alertContent.ts";
import * as PhoneNotifications from "./PhoneNotifications.ts";

const COALESCE = "2 seconds";
const MAX_QUEUED_ALERTS = 100;
const MAX_REMEMBERED_ALERTS = 1000;

/** Turns orchestration events into phone alerts, one look at a thread per burst of events. */
export class PhoneNotificationReactor extends Context.Service<
  PhoneNotificationReactor,
  {
    readonly start: () => Effect.Effect<void, never, Scope.Scope>;
    readonly handle: (event: OrchestrationV2DomainEvent) => Effect.Effect<void>;
    /** Resolves once every look that is due has run and its alerts are sent. */
    readonly drain: Effect.Effect<void>;
  }
>()("t3/notifications/PhoneNotificationReactor") {}

const make = Effect.gen(function* () {
  const engine = yield* Orchestrator.OrchestratorV2;
  const projections = yield* ProjectionStore.ProjectionStoreV2;
  const projects = yield* ProjectStore.ProjectStoreV2;
  const notifications = yield* PhoneNotifications.PhoneNotifications;
  // Nothing from before this start is news, such as a question restored as pending.
  const since = yield* DateTime.now;
  const isNew = (at: DateTime.Utc) => DateTime.isGreaterThanOrEqualTo(at, since);

  /** Threads due a look, with the runs that ended since the last one. */
  const due = new Map<ThreadId, Set<RunId>>();
  /** Ended runs whose alert waits for their background work. */
  const held = new Map<ThreadId, RunId>();
  const told = new Set<string>();
  let queued = 0;

  const sender = yield* makeDrainableWorker((alert: PhoneNotifications.PhoneAlert) =>
    notifications.deliver(alert).pipe(Effect.ensuring(Effect.sync(() => queued--))),
  );

  const tell = Effect.fnUntraced(function* (
    event: Omit<PhoneNotifications.PhoneAlert, "details">,
    request?: { readonly threadId: ThreadId; readonly requestId: RuntimeRequestId },
  ) {
    const alert: PhoneNotifications.PhoneAlert = {
      ...event,
      details: readAlertDetails({
        kind: event.kind,
        threadId: event.threadId,
        requestThreadId: request?.threadId ?? event.threadId,
        ...(request === undefined ? {} : { requestId: request.requestId }),
      }).pipe(
        Effect.provideService(ProjectionStore.ProjectionStoreV2, projections),
        Effect.provideService(ProjectStore.ProjectStoreV2, projects),
      ),
    };
    if (told.has(alert.alertId)) return;
    told.add(alert.alertId);
    if (told.size > MAX_REMEMBERED_ALERTS) told.delete(told.values().next().value!);
    if (queued >= MAX_QUEUED_ALERTS) {
      yield* Effect.logWarning("notification dropped: too many are waiting to be sent");
      return;
    }
    queued++;
    yield* sender.enqueue(alert);
  });

  /** The thread a list shows for an unlisted one, or itself when none leads to it. */
  const listedAncestor = Effect.fnUntraced(function* (shell: OrchestrationV2ThreadShell) {
    const seen = new Set<ThreadId>([shell.id]);
    let parentId = shell.lineage.parentThreadId;
    while (parentId !== null && !seen.has(parentId)) {
      seen.add(parentId);
      const parent = yield* projections.findThread(parentId);
      if (parent === null || parent.deletedAt !== null) break;
      if (isListedThreadLineage(parent.lineage)) return parent.id;
      parentId = parent.lineage.parentThreadId;
    }
    return shell.id;
  });

  const look = Effect.fnUntraced(function* (threadId: ThreadId, endedRuns: ReadonlySet<RunId>) {
    const shell = yield* projections.getThreadShell(threadId);
    if (shell === null || shell.deletedAt !== null || shell.archivedAt !== null) {
      held.delete(threadId);
      return;
    }
    const listed = isListedThreadLineage(shell.lineage);
    const request = shell.pendingRuntimeRequest;
    if (request !== null && request.kind !== "auth_refresh" && isNew(request.createdAt)) {
      const asksUser =
        listed || shell.lineage.relationshipToParent !== "subagent" || subagentAwaitsUser(shell);
      if (asksUser) {
        yield* tell(
          {
            kind: request.kind === "user_input" ? "question" : "approval",
            threadId: listed ? shell.id : yield* listedAncestor(shell),
            alertId: request.id,
          },
          { threadId: shell.id, requestId: request.id },
        );
      }
    }

    // Child threads report to their parent, as does a task a linked server sent here.
    if (!listed || shell.delegatedFrom != null) return;
    const runId = shell.latestRunId;
    if (runId === null || (!endedRuns.has(runId) && held.get(threadId) !== runId)) {
      // A newer run took over; its own end is what to tell.
      held.delete(threadId);
      return;
    }
    if (shell.activityRunStatus != null || shell.status === "queued") return;
    if (
      (shell.status !== "completed" && shell.status !== "failed") ||
      shell.latestRunStopRequested === true
    ) {
      held.delete(threadId);
      return;
    }
    // A failure is news at once, whatever still runs beside it.
    if (
      shell.status === "completed" &&
      (backgroundWorkHoldsCompletion(shell.pendingBackgroundTasks ?? []) ||
        monitorHoldsWakeCompletion(shell))
    ) {
      held.set(threadId, runId);
      return;
    }
    held.delete(threadId);
    yield* tell({
      kind: shell.status === "failed" ? "failed" : "finished",
      threadId,
      alertId: runId,
    });
  });

  const looks = yield* FiberSet.make<void>();

  const schedule = Effect.fnUntraced(function* (threadId: ThreadId, endedRun?: RunId) {
    let runs = due.get(threadId);
    if (runs === undefined) {
      runs = new Set();
      due.set(threadId, runs);
      const taken = runs;
      yield* FiberSet.run(
        looks,
        Effect.sleep(COALESCE).pipe(
          Effect.andThen(Effect.suspend(() => (due.delete(threadId), look(threadId, taken)))),
          Effect.catchCause((cause) =>
            Effect.logWarning("checking a thread for notifications failed", { threadId, cause }),
          ),
        ),
      );
    }
    if (endedRun !== undefined) runs.add(endedRun);
  });

  // Runs for every domain event, token deltas included; most return before reading anything.
  const handle: PhoneNotificationReactor["Service"]["handle"] = Effect.fnUntraced(
    function* (event) {
      let endedRun: RunId | undefined;
      let relevant = false;
      switch (event.type) {
        case "run.updated": {
          const run = event.payload;
          if (
            (run.status === "completed" || run.status === "failed") &&
            run.completedAt !== null &&
            isNew(run.completedAt)
          ) {
            endedRun = run.id;
            relevant = true;
          }
          break;
        }
        // An answer matters too: it can bring a second waiting request to the front.
        case "runtime-request.updated":
          relevant = event.payload.kind !== "auth_refresh" && isNew(event.payload.createdAt);
          break;
        case "turn-item.updated":
          relevant = turnItemCanChangeUserWait(event.payload);
          break;
      }
      // While an alert is held, anything that can end background work is worth another look.
      if (
        !relevant &&
        held.has(event.threadId) &&
        event.type !== "message.updated" &&
        (event.type !== "turn-item.updated" || turnItemUpdateCanEndBackgroundWork(event.payload))
      ) {
        relevant = true;
      }
      if (!relevant) return;
      // A look already due takes this in without asking again.
      if (!due.has(event.threadId) && !(yield* notifications.canDeliver)) {
        // Otherwise turning notifications back on would tell of runs that ended long ago.
        held.clear();
        return;
      }
      yield* schedule(event.threadId, endedRun);
    },
  );

  const start: PhoneNotificationReactor["Service"]["start"] = Effect.fn(
    "PhoneNotificationReactor.start",
  )(function* () {
    yield* forkParked(
      Stream.runForEach(engine.streamDomainEvents, handle).pipe(
        Effect.catchCause((cause) =>
          Effect.logWarning("phone notification stream failed", { cause }),
        ),
      ),
    );
  });

  return PhoneNotificationReactor.of({
    start,
    handle,
    drain: FiberSet.awaitEmpty(looks).pipe(Effect.andThen(sender.drain)),
  });
});

export const layer = Layer.effect(PhoneNotificationReactor, make);
