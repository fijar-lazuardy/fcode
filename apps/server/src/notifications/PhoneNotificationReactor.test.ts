import { assert, it } from "@effect/vitest";
import {
  CommandId,
  EventId,
  MessageId,
  type OrchestrationV2DomainEvent,
  type OrchestrationV2Run,
  ProjectId,
  ProviderDriverKind,
  ProviderInstanceId,
  RuntimeRequestId,
  ThreadId,
} from "@t3tools/contracts";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as TestClock from "effect/testing/TestClock";
import type * as ProviderAdapter from "@t3tools/provider-core/server/ProviderAdapter";

import { CodexProviderCapabilitiesV2 } from "../orchestration-v2/Adapters/CodexAdapterV2.ts";
import * as EventSink from "../orchestration-v2/EventSink.ts";
import * as Orchestrator from "../orchestration-v2/Orchestrator.ts";
import * as ProjectionStore from "../orchestration-v2/ProjectionStore.ts";
import * as ProjectStore from "../orchestration-v2/ProjectStore.ts";
import * as ProviderAdapterRegistry from "../orchestration-v2/ProviderAdapterRegistry.ts";
import * as ProviderReplayHarness from "../orchestration-v2/testkit/ProviderReplayHarness.ts";
import * as SqlitePersistence from "../persistence/Sqlite.ts";
import * as PhoneNotificationReactor from "./PhoneNotificationReactor.ts";
import * as PhoneNotifications from "./PhoneNotifications.ts";

const instanceId = ProviderInstanceId.make("codex");
const modelSelection = { instanceId, model: "gpt-5.1-codex" };
const adapter = {
  instanceId,
  driver: ProviderDriverKind.make("codex"),
  getCapabilities: () => Effect.succeed(CodexProviderCapabilitiesV2),
  planSelectionTransition: () => Effect.succeed({ type: "apply_on_next_turn" as const }),
  openSession: () => Effect.die("No provider process needed for notifications"),
} as ProviderAdapter.ProviderAdapterV2["Service"];

const layerTest = (
  alerts: Array<PhoneNotifications.PhoneAlert>,
  canDeliver: () => boolean = () => true,
) => {
  const layerDatabase = SqlitePersistence.layerMemory;
  return PhoneNotificationReactor.layer.pipe(
    Layer.provide(
      Layer.mock(PhoneNotifications.PhoneNotifications)({
        canDeliver: Effect.sync(canDeliver),
        deliver: (alert) => Effect.sync(() => void alerts.push(alert)),
      }),
    ),
    Layer.provideMerge(
      Layer.mergeAll(
        layerDatabase,
        ProjectionStore.layer.pipe(Layer.provide(layerDatabase)),
        ProjectStore.layer.pipe(Layer.provide(layerDatabase)),
        ProviderReplayHarness.layerWithRegistry(
          { name: "phone-notifications" },
          ProviderAdapterRegistry.layerFromAdapters([adapter]),
          { databaseLayer: layerDatabase, runEffectWorker: false },
        ),
      ),
    ),
  );
};

let sequence = 0;
const nextId = (prefix: string) => `${prefix}:${++sequence}`;

/** Commits an event and shows it to the reactor, as the domain event stream would. */
const happen = Effect.fn(function* (event: Record<string, unknown>) {
  const sink = yield* EventSink.EventSinkV2;
  const reactor = yield* PhoneNotificationReactor.PhoneNotificationReactor;
  const complete = {
    id: EventId.make(nextId("event")),
    occurredAt: yield* DateTime.now,
    ...event,
  } as OrchestrationV2DomainEvent;
  yield* sink.write({ events: [complete] });
  yield* reactor.handle(complete);
});

const settle = Effect.gen(function* () {
  const reactor = yield* PhoneNotificationReactor.PhoneNotificationReactor;
  yield* TestClock.adjust("2 seconds");
  yield* reactor.drain;
});

const createThread = Effect.fn(function* (id: string) {
  const orchestrator = yield* Orchestrator.OrchestratorV2;
  const threadId = ThreadId.make(id);
  yield* orchestrator.dispatch({
    type: "thread.create",
    commandId: CommandId.make(nextId("command")),
    threadId,
    projectId: ProjectId.make("project:notifications"),
    title: "Secret title",
    modelSelection,
    runtimeMode: "full-access",
    interactionMode: "default",
    branch: null,
    worktreePath: null,
    createdBy: "user",
    creationSource: "web",
  });
  return threadId;
});

const send = Effect.fn(function* (
  threadId: ThreadId,
  mode: "start_immediately" | "queue_after_active",
) {
  const orchestrator = yield* Orchestrator.OrchestratorV2;
  const projections = yield* ProjectionStore.ProjectionStoreV2;
  yield* orchestrator.dispatch({
    type: "message.dispatch",
    commandId: CommandId.make(nextId("command")),
    threadId,
    messageId: MessageId.make(nextId("message")),
    text: "Do the thing",
    attachments: [],
    dispatchMode: { type: mode },
    createdBy: "user",
    creationSource: "web",
  });
  return (yield* projections.getThreadRecords(threadId, ["runs"])).runs.toSorted(
    (left, right) => right.ordinal - left.ordinal,
  )[0]!;
});

const end = Effect.fn(function* (
  run: OrchestrationV2Run,
  status: "completed" | "failed" | "interrupted",
  started = true,
) {
  const now = yield* DateTime.now;
  yield* happen({
    type: "run.updated",
    threadId: run.threadId,
    runId: run.id,
    payload: { ...run, status, startedAt: started ? now : null, completedAt: now },
  });
});

const ask = Effect.fn(function* (
  run: OrchestrationV2Run,
  id: string,
  kind: "command" | "user_input" | "auth_refresh",
  status: "pending" | "resolved",
  createdAt?: DateTime.Utc,
) {
  const now = yield* DateTime.now;
  yield* happen({
    type: "runtime-request.updated",
    threadId: run.threadId,
    payload: {
      id: RuntimeRequestId.make(id),
      nodeId: run.rootNodeId!,
      providerTurnId: null,
      nativeRequestRef: null,
      kind,
      status,
      responseCapability: { type: "message" },
      createdAt: createdAt ?? now,
      resolvedAt: status === "pending" ? null : now,
    },
  });
});

/** Hands a task to a worker thread and returns the worker's run. */
const delegate = Effect.fn(function* (run: OrchestrationV2Run) {
  const orchestrator = yield* Orchestrator.OrchestratorV2;
  const projections = yield* ProjectionStore.ProjectionStoreV2;
  yield* orchestrator.dispatch({
    type: "delegated_task.request",
    commandId: CommandId.make(nextId("command")),
    parentThreadId: run.threadId,
    parentRunId: run.id,
    parentNodeId: run.rootNodeId!,
    task: "Research",
    completionWake: "settled_only",
    modelSelection,
    runtimeMode: "full-access",
    interactionMode: "default",
    createdBy: "agent",
    creationSource: "mcp",
  });
  const child = (yield* projections.getThreadProjection(run.threadId)).subagents[0]!.childThreadId!;
  return (yield* projections.getThreadRecords(child, ["runs"])).runs[0]!;
});

/** Settles the worker's card in its parent. */
const workerDone = Effect.fn(function* (parent: ThreadId) {
  const projections = yield* ProjectionStore.ProjectionStoreV2;
  const item = (yield* projections.getThreadProjection(parent)).turnItems.find(
    (candidate) => candidate.type === "subagent",
  )!;
  const now = yield* DateTime.now;
  yield* happen({
    type: "turn-item.updated",
    threadId: parent,
    payload: { ...item, status: "completed", completedAt: now, updatedAt: now },
  });
});

const told = (alerts: Array<PhoneNotifications.PhoneAlert>) =>
  alerts.splice(0).map((alert) => [alert.kind, alert.threadId, alert.alertId]);

it.effect("tells a finished or failed turn once, and nothing about one the user stopped", () => {
  const alerts: Array<PhoneNotifications.PhoneAlert> = [];
  return Effect.gen(function* () {
    const finished = yield* createThread("thread:finished");
    const run = yield* send(finished, "start_immediately");
    yield* end(run, "completed");
    yield* end(run, "completed");
    yield* settle;
    yield* end(run, "completed");
    yield* settle;
    assert.deepStrictEqual(told(alerts), [["finished", finished, run.id]]);

    const failed = yield* createThread("thread:failed");
    const failedRun = yield* send(failed, "start_immediately");
    yield* end(failedRun, "failed", false);
    const stopped = yield* createThread("thread:stopped");
    yield* end(yield* send(stopped, "start_immediately"), "interrupted");
    yield* settle;
    assert.deepStrictEqual(told(alerts), [["failed", failed, failedRun.id]]);
  }).pipe(Effect.provide(layerTest(alerts)));
});

it.effect("gives one notice for a turn with a queued follow-up", () => {
  const alerts: Array<PhoneNotifications.PhoneAlert> = [];
  return Effect.gen(function* () {
    const threadId = yield* createThread("thread:queued");
    const first = yield* send(threadId, "start_immediately");
    const second = yield* send(threadId, "queue_after_active");
    yield* end(first, "completed");
    yield* settle;
    assert.deepStrictEqual(told(alerts), []);
    yield* end(second, "completed");
    yield* settle;
    assert.deepStrictEqual(told(alerts), [["finished", threadId, second.id]]);
  }).pipe(Effect.provide(layerTest(alerts)));
});

it.effect("waits for delegated workers, and asks under the parent for a worker", () => {
  const alerts: Array<PhoneNotifications.PhoneAlert> = [];
  return Effect.gen(function* () {
    const parent = yield* createThread("thread:lead");
    const run = yield* send(parent, "start_immediately");
    const childRun = yield* delegate(run);

    yield* ask(childRun, "request:child", "command", "pending");
    yield* settle;
    assert.deepStrictEqual(told(alerts), [["approval", parent, "request:child"]]);

    yield* ask(childRun, "request:child", "command", "resolved");
    yield* end(run, "completed");
    yield* settle;
    // The worker still runs, so the lead has not finished.
    assert.deepStrictEqual(told(alerts), []);

    yield* end(childRun, "completed");
    yield* workerDone(parent);
    yield* settle;
    assert.deepStrictEqual(told(alerts), [["finished", parent, run.id]]);
  }).pipe(Effect.provide(layerTest(alerts)));
});

it.effect("tells a failure at once, even with a worker still running", () => {
  const alerts: Array<PhoneNotifications.PhoneAlert> = [];
  return Effect.gen(function* () {
    const parent = yield* createThread("thread:lead-failed");
    const run = yield* send(parent, "start_immediately");
    yield* delegate(run);
    yield* end(run, "failed");
    yield* settle;
    assert.deepStrictEqual(told(alerts), [["failed", parent, run.id]]);
  }).pipe(Effect.provide(layerTest(alerts)));
});

it.effect("forgets a waiting notice when notifications are off as its work ends", () => {
  const alerts: Array<PhoneNotifications.PhoneAlert> = [];
  let on = true;
  return Effect.gen(function* () {
    const parent = yield* createThread("thread:lead-off");
    const run = yield* send(parent, "start_immediately");
    const childRun = yield* delegate(run);
    yield* end(run, "completed");
    yield* settle;
    on = false;
    yield* end(childRun, "completed");
    yield* workerDone(parent);
    yield* settle;
    on = true;
    yield* workerDone(parent);
    yield* settle;
    assert.deepStrictEqual(told(alerts), []);
  }).pipe(Effect.provide(layerTest(alerts, () => on)));
});

it.effect("tells a request once, and nothing answered in time or older than this start", () => {
  const alerts: Array<PhoneNotifications.PhoneAlert> = [];
  return Effect.gen(function* () {
    const threadId = yield* createThread("thread:asking");
    const run = yield* send(threadId, "start_immediately");
    yield* ask(run, "request:answered", "command", "pending");
    yield* ask(run, "request:answered", "command", "resolved");
    yield* ask(
      run,
      "request:restored",
      "user_input",
      "pending",
      DateTime.subtract(yield* DateTime.now, { hours: 1 }),
    );
    yield* settle;
    yield* ask(run, "request:restored", "user_input", "resolved");
    yield* ask(run, "request:sign-in", "auth_refresh", "pending");
    yield* settle;
    assert.deepStrictEqual(told(alerts), []);
    yield* ask(run, "request:sign-in", "auth_refresh", "resolved");

    yield* ask(run, "request:question", "user_input", "pending");
    yield* settle;
    yield* ask(run, "request:question", "user_input", "pending");
    yield* settle;
    assert.deepStrictEqual(told(alerts), [["question", threadId, "request:question"]]);
  }).pipe(Effect.provide(layerTest(alerts)));
});
