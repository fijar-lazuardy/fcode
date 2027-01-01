import * as NodeCrypto from "@effect/platform-node/NodeCrypto";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { assert, it } from "@effect/vitest";
import {
  type AgentTeam,
  AgentTeamId,
  CommandId,
  EventId,
  MessageId,
  type OrchestrationV2ProviderFailure,
  ProjectId,
  ProviderDriverKind,
  ProviderInstanceId,
  ProviderTurnId,
  type RunId,
  type ServerProvider,
  ThreadId,
  TurnItemId,
} from "@t3tools/contracts";
import type * as ProviderAdapter from "@t3tools/provider-core/server/ProviderAdapter";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as TestClock from "effect/testing/TestClock";

import * as IdAllocator from "@t3tools/provider-core/server/IdAllocator";
import * as ServerConfig from "../config.ts";
import * as ServerSettings from "../serverSettings.ts";
import * as SqlitePersistence from "../persistence/Sqlite.ts";
import * as ProviderInstanceRegistry from "../provider/ProviderInstanceRegistry.ts";
import * as ProviderRegistry from "../provider/ProviderRegistry.ts";
import * as GitVcsDriver from "../vcs/GitVcsDriver.ts";
import { CodexProviderCapabilitiesV2 } from "./Adapters/CodexAdapterV2.ts";
import * as CheckpointRollbackService from "./CheckpointRollbackService.ts";
import * as CommandReceiptStore from "./CommandReceiptStore.ts";
import {
  delegatedTaskFallbackEffectId,
  MODEL_FALLBACK_INTERRUPT_REASON,
  pausedOnUsageLimit,
} from "./delegatedTaskFallback.ts";
import { runDelegatedTaskFallback } from "./DelegatedTaskFallbackRunner.ts";
import * as EffectOutbox from "./EffectOutbox.ts";
import * as EffectWorker from "./EffectWorker.ts";
import * as EventSink from "./EventSink.ts";
import * as EventStore from "./EventStore.ts";
import * as Orchestrator from "./Orchestrator.ts";
import * as ProjectionStore from "./ProjectionStore.ts";
import * as ProjectStore from "./ProjectStore.ts";
import * as ProviderAdapterRegistry from "./ProviderAdapterRegistry.ts";
import * as ProviderEventIngestor from "./ProviderEventIngestor.ts";
import * as ProviderRuntimeRecoveryService from "./ProviderRuntimeRecoveryService.ts";
import * as ProviderSessionManager from "./ProviderSessionManager.ts";
import * as ProviderTurnControlService from "./ProviderTurnControlService.ts";
import * as ProviderTurnStartService from "./ProviderTurnStartService.ts";
import * as RunFinalizationService from "./RunFinalizationService.ts";
import * as RuntimeRequestService from "./RuntimeRequestService.ts";
import * as ThreadCommandExecutor from "./ThreadCommandExecutor.ts";
import * as ThreadManagementService from "./ThreadManagementService.ts";
import * as ThreadTitleRegenerationService from "./ThreadTitleRegenerationService.ts";
import * as ProviderReplayHarness from "./testkit/ProviderReplayHarness.ts";

const instanceId = ProviderInstanceId.make("codex");
const driver = ProviderDriverKind.make("codex");
const selection = (model: string) => ({ instanceId, model });
const first = selection("gpt-5");
const backup = selection("gpt-5-mini");
const lastBackup = selection("gpt-5-nano");
const teamId = AgentTeamId.make("team-1");
const team: AgentTeam = {
  name: "Core",
  lead: first,
  roles: { review: { modelSelection: first }, implementation: { modelSelection: first } },
  flow: "auto",
  steps: ["implementation", "review"],
  planApproval: false,
  maxParallel: 2,
  maxReviewRounds: 1,
};

const usageLimited = "gpt-5-limited";
const folderModel = "gpt-5-folder";
const worktreePath = "/tmp/fallback-worktree";
const RESET_AT = "2027-01-01T00:00:00.000Z";
const provider: ServerProvider = {
  instanceId,
  driver,
  enabled: true,
  installed: true,
  version: "test",
  status: "ready",
  auth: { status: "authenticated" },
  checkedAt: "2026-09-13T00:00:00.000Z",
  models: [first, backup, lastBackup, selection(usageLimited)].map(({ model }) => ({
    slug: model,
    name: model,
    isCustom: false,
    capabilities: null,
  })),
  slashCommands: [],
  skills: [],
  usageLimits: {
    checkedAt: "2026-09-13T00:00:00.000Z",
    windows: [
      {
        id: "model",
        label: "Model limit",
        kind: "other",
        usedPercent: 100,
        modelIds: [usageLimited],
      },
    ],
  },
};

const adapter = {
  instanceId,
  driver,
  getCapabilities: () => Effect.succeed(CodexProviderCapabilitiesV2),
  planSelectionTransition: () => Effect.succeed({ type: "apply_on_next_turn" as const }),
  openSession: () => Effect.die("No provider process needed for fallback tests"),
} as ProviderAdapter.ProviderAdapterV2["Service"];

const makeLayer = () => {
  const layerDatabase = SqlitePersistence.layerMemory;
  const layerSettings = ServerSettings.layerTest({ agentTeams: { [teamId]: team } }).pipe(
    Layer.orDie,
  );
  const layerStores = Layer.mergeAll(
    EventStore.layer,
    ProjectionStore.layer,
    ProjectStore.layer,
    CommandReceiptStore.layer,
  ).pipe(Layer.provide(layerDatabase));
  const layerAdapters = ProviderAdapterRegistry.layerFromAdapters([adapter]);
  const layerReplay = ProviderReplayHarness.layerWithRegistry(
    { name: "delegated-task-fallback" },
    layerAdapters,
    { databaseLayer: layerDatabase, runEffectWorker: false, serverSettingsLayer: layerSettings },
  );
  const layerIngestor = ProviderEventIngestor.layer.pipe(
    Layer.provide(
      Layer.mergeAll(
        Layer.mock(ProviderInstanceRegistry.ProviderInstanceRegistry)({
          getInstance: () => Effect.undefined,
        }),
        layerStores,
        layerReplay,
        IdAllocator.layer,
        ThreadCommandExecutor.layer,
        GitVcsDriver.layer.pipe(
          Layer.provide(ServerConfig.layerTest(process.cwd(), { prefix: "fallback-git-" })),
          Layer.provide(Layer.mergeAll(NodeServices.layer, NodeCrypto.layer)),
        ),
      ),
    ),
  );
  return Layer.mergeAll(
    layerStores,
    layerReplay,
    layerSettings,
    layerIngestor,
    layerAdapters,
    ProviderRuntimeRecoveryService.layer.pipe(
      Layer.provide(Layer.mergeAll(layerReplay, layerSettings, IdAllocator.layer, layerStores)),
    ),
    ThreadManagementService.layer.pipe(
      Layer.provide(Layer.mergeAll(layerReplay, layerSettings, layerStores)),
    ),
    Layer.mock(ProviderRegistry.ProviderRegistry)({
      getProviders: Effect.succeed([provider]),
      refreshInstance: () => Effect.succeed([provider]),
      // Only the folder's own config lists this model, and only once it has been scanned.
      refreshWorkspaceSnapshot: ({ cwd }) =>
        Effect.succeed([
          {
            ...provider,
            workspaceSnapshots: [
              {
                cwd,
                checkedAt: provider.checkedAt,
                models: [
                  ...provider.models,
                  { slug: folderModel, name: folderModel, isCustom: false, capabilities: null },
                ],
                slashCommands: [],
                skills: [],
              },
            ],
          },
        ]),
    }),
  );
};

const projection = (threadId: ThreadId) =>
  Effect.flatMap(Orchestrator.OrchestratorV2, (orchestrator) =>
    orchestrator.getThreadProjection(threadId),
  );

/** A lead with a running turn and one delegated role task whose child run is open. */
const startTask = (
  key: string,
  options?: {
    readonly role?: "implementation" | "review";
    readonly fallbackModels?: ReadonlyArray<typeof first>;
    readonly worktreePath?: string;
  },
) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const threadId = ThreadId.make(`thread:${key}`);
    yield* orchestrator.dispatch({
      type: "thread.create",
      commandId: CommandId.make(`create:${key}`),
      threadId,
      projectId: ProjectId.make("project:fallback"),
      title: "Lead",
      modelSelection: first,
      runtimeMode: "full-access",
      interactionMode: "default",
      agentTeamId: teamId,
      branch: null,
      worktreePath: options?.worktreePath ?? null,
      createdBy: "user",
      creationSource: "web",
    });
    yield* orchestrator.dispatch({
      type: "message.dispatch",
      commandId: CommandId.make(`message:${key}`),
      threadId,
      messageId: MessageId.make(`message:${key}`),
      text: "Please handle this.",
      attachments: [],
      modelSelection: first,
      dispatchMode: { type: "start_immediately" },
      createdBy: "user",
      creationSource: "web",
    });
    yield* orchestrator.dispatch({
      type: "team_brief.set",
      commandId: CommandId.make(`brief:${key}`),
      threadId,
      goal: "Ship it",
      doneWhen: ["Tests pass"],
    });
    const leadRun = (yield* projection(threadId)).runs[0]!;
    const role = options?.role ?? "implementation";
    yield* orchestrator.dispatch({
      type: "delegated_task.request",
      commandId: CommandId.make(`delegate:${key}`),
      parentThreadId: threadId,
      parentRunId: leadRun.id,
      parentNodeId: leadRun.rootNodeId!,
      task: "Do the work",
      role,
      ...(role === "review" ? { access: "read-only" as const } : {}),
      modelSelection: first,
      fallbackModels: options?.fallbackModels ?? [backup],
      runtimeMode: "full-access",
      interactionMode: "default",
      completionWake: "always",
      createdBy: "agent",
      creationSource: "mcp",
    });
    const task = (yield* projection(threadId)).subagents[0]!;
    const childThreadId = task.childThreadId!;
    const childRun = (yield* projection(childThreadId)).runs[0]!;
    return { threadId, leadRun, task, childThreadId, childRun };
  });

const writeRunStatus = (
  threadId: ThreadId,
  runId: RunId,
  status: "failed" | "interrupted" | "completed" | "running",
) =>
  Effect.gen(function* () {
    const eventSink = yield* EventSink.EventSinkV2;
    const run = (yield* projection(threadId)).runs.find((candidate) => candidate.id === runId)!;
    const now = yield* DateTime.now;
    yield* eventSink.write({
      events: [
        {
          id: EventId.make(`run:${runId}:${status}`),
          type: "run.updated",
          threadId,
          runId,
          providerInstanceId: run.providerInstanceId,
          occurredAt: now,
          payload: {
            ...run,
            status,
            startedAt: run.startedAt ?? now,
            completedAt: status === "running" ? null : now,
          },
        },
      ],
    });
  });

const writeItem = (
  threadId: ThreadId,
  runId: RunId,
  key: string,
  item:
    | { readonly type: "error"; readonly failure: OrchestrationV2ProviderFailure }
    | { readonly type: "assistant_message"; readonly text: string }
    | { readonly type: "pause" },
) =>
  Effect.gen(function* () {
    const eventSink = yield* EventSink.EventSinkV2;
    const run = (yield* projection(threadId)).runs.find((candidate) => candidate.id === runId)!;
    const now = yield* DateTime.now;
    const base = {
      id: TurnItemId.make(`turn-item:${runId}:${key}`),
      threadId,
      runId,
      nodeId: run.rootNodeId,
      providerThreadId: null,
      providerTurnId: null,
      nativeItemRef: null,
      parentItemId: null,
      ordinal: 50,
      title: null,
      startedAt: now,
      completedAt: now,
      updatedAt: now,
    };
    yield* eventSink.write({
      events: [
        {
          id: EventId.make(`item:${runId}:${key}`),
          type: "turn-item.updated",
          threadId,
          providerInstanceId: run.providerInstanceId,
          occurredAt: now,
          payload:
            item.type === "error"
              ? { ...base, type: "error", status: "failed", failure: item.failure }
              : item.type === "pause"
                ? {
                    ...base,
                    type: "system_notice",
                    status: "completed",
                    message: "Paused until the usage limit resets.",
                    usageLimitPause: true,
                  }
                : {
                    ...base,
                    type: "assistant_message",
                    status: "completed",
                    messageId: MessageId.make(`assistant:${runId}:${key}`),
                    text: item.text,
                    streaming: false,
                  },
        },
      ],
    });
  });

const failRun = (
  threadId: ThreadId,
  runId: RunId,
  failureClass: OrchestrationV2ProviderFailure["class"],
) =>
  Effect.gen(function* () {
    yield* writeItem(threadId, runId, "error", {
      type: "error",
      failure: {
        class: failureClass,
        code: null,
        message: `It broke: ${failureClass}`,
        retryable: false,
        ...(failureClass === "usage_limit" ? { resetAt: RESET_AT } : {}),
      },
    });
    yield* writeRunStatus(threadId, runId, "failed");
  });

// A paused run is a running one with a live provider turn and the adapter's notice.
const pauseRun = (threadId: ThreadId, runId: RunId) =>
  Effect.gen(function* () {
    const eventSink = yield* EventSink.EventSinkV2;
    yield* writeRunStatus(threadId, runId, "running");
    const run = (yield* projection(threadId)).runs.find((candidate) => candidate.id === runId)!;
    const now = yield* DateTime.now;
    yield* eventSink.write({
      events: [
        {
          id: EventId.make(`turn:${runId}`),
          type: "provider-turn.updated",
          threadId,
          runId,
          providerInstanceId: run.providerInstanceId,
          occurredAt: now,
          payload: {
            id: ProviderTurnId.make(`provider-turn:${runId}`),
            providerThreadId: run.providerThreadId!,
            nodeId: run.rootNodeId!,
            runAttemptId: run.activeAttemptId,
            nativeTurnRef: null,
            ordinal: 1,
            status: "running",
            startedAt: now,
            completedAt: null,
          },
        },
      ],
    });
    yield* writeItem(threadId, runId, "pause", { type: "pause" });
  });

// Recovery reacts to the ended run before it returns, then the effect runs as the worker would.
const fallBack = (childThreadId: ThreadId, runId: RunId) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    yield* orchestrator.recoverDelegatedTasks;
    yield* runDelegatedTaskFallback({ childThreadId, runId, pause: false });
    yield* orchestrator.recoverDelegatedTasks;
  });

const taskOf = (threadId: ThreadId) =>
  projection(threadId).pipe(Effect.map((thread) => thread.subagents[0]!));

const wakeCount = (threadId: ThreadId) =>
  projection(threadId).pipe(
    Effect.map((thread) => thread.runs[0]!.delegatedCompletion?.delivery?.taskIds.length ?? 0),
  );

it.layer(makeLayer())("delegated task model fallback", (it) => {
  it.effect.each(["usage_limit", "provider_error", "transport_error", "unknown"] as const)(
    "switches to the backup in the same child and task after %s",
    (failureClass) =>
      Effect.gen(function* () {
        const { threadId, task, childThreadId, childRun } = yield* startTask(failureClass);
        yield* failRun(childThreadId, childRun.id, failureClass);
        yield* fallBack(childThreadId, childRun.id);
        // A second delivery of the effect, as after a crash, starts nothing more.
        yield* runDelegatedTaskFallback({ childThreadId, runId: childRun.id, pause: false });

        const parent = yield* projection(threadId);
        assert.equal(parent.subagents.length, 1);
        const switched = parent.subagents[0]!;
        assert.equal(switched.id, task.id);
        assert.isNull(switched.result);
        assert.equal(switched.model, backup.model);
        assert.deepEqual(switched.fallbackModels, []);
        assert.deepEqual(switched.modelAttempts, [
          {
            providerInstanceId: instanceId,
            model: first.model,
            outcome: "failed",
            reason: `${failureClass}: It broke: ${failureClass}`,
          },
        ]);
        const child = yield* projection(childThreadId);
        assert.equal(child.runs.length, 2);
        assert.equal(child.runs[1]!.modelSelection.model, backup.model);
        assert.equal(child.runs[1]!.delegatedTaskId, task.id);
        assert.isTrue(
          child.turnItems.some(
            (item) =>
              item.type === "system_notice" &&
              item.message.startsWith(
                `Switched from codex/${first.model} to codex/${backup.model}`,
              ),
          ),
        );
        assert.equal(yield* wakeCount(threadId), 0);
      }),
  );

  it.effect.each(["permission_error", "validation_error"] as const)(
    "settles without switching after %s",
    (failureClass) =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const { threadId, childThreadId, childRun } = yield* startTask(failureClass);
        yield* failRun(childThreadId, childRun.id, failureClass);
        yield* orchestrator.recoverDelegatedTasks;
        assert.equal((yield* taskOf(threadId)).status, "failed");
        assert.equal((yield* projection(childThreadId)).runs.length, 1);
      }),
  );

  it.effect("does not switch when the user interrupts the run", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, childThreadId, childRun } = yield* startTask("user-interrupt");
      yield* orchestrator.dispatch({
        type: "run.interrupt",
        commandId: CommandId.make("interrupt:user"),
        threadId: childThreadId,
        runId: childRun.id,
      });
      yield* writeRunStatus(childThreadId, childRun.id, "interrupted");
      yield* fallBack(childThreadId, childRun.id);
      assert.equal((yield* taskOf(threadId)).status, "interrupted");
      assert.equal((yield* projection(childThreadId)).runs.length, 1);
    }),
  );

  it.effect("sends the task afresh when nothing was done, and continues partial work", () =>
    Effect.gen(function* () {
      const prompts = yield* Effect.forEach(["fresh", "partial"] as const, (key) =>
        Effect.gen(function* () {
          const { childThreadId, childRun } = yield* startTask(key);
          if (key === "partial") {
            yield* writeItem(childThreadId, childRun.id, "text", {
              type: "assistant_message",
              text: "Half done",
            });
          }
          yield* failRun(childThreadId, childRun.id, "provider_error");
          yield* fallBack(childThreadId, childRun.id);
          const child = yield* projection(childThreadId);
          const run = child.runs[1]!;
          return {
            run,
            text: child.messages.find((message) => message.id === run.userMessageId)!.text,
          };
        }),
      );
      const [fresh, partial] = prompts as [(typeof prompts)[number], (typeof prompts)[number]];
      assert.include(fresh.text, "Do the work");
      assert.notInclude(fresh.text, "stopped partway");
      assert.isTrue(fresh.run.freshContext);
      assert.include(partial.text, "Do the work");
      assert.include(partial.text, "stopped partway");
      assert.notEqual(partial.run.freshContext, true);
    }),
  );

  it.effect("keeps the review verdict and does not use another review round", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, task, childThreadId, childRun } = yield* startTask("review", {
        role: "review",
      });
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* fallBack(childThreadId, childRun.id);
      const run = (yield* projection(childThreadId)).runs[1]!;
      assert.deepEqual(run.outputSchema, childRun.outputSchema);
      // Review rounds are counted from the lead's tasks, so a switch must not add one.
      assert.deepEqual(
        (yield* projection(threadId)).subagents.map((candidate) => candidate.id),
        [task.id],
      );
      yield* orchestrator.dispatch({
        type: "run.output.submit",
        commandId: CommandId.make("submit:review"),
        threadId: childThreadId,
        runId: run.id,
        value: { checks: { "1": { status: "pass", reason: "Ran them" } }, findings: [] },
      });
      yield* writeRunStatus(childThreadId, run.id, "completed");
      yield* orchestrator.recoverDelegatedTasks;
      assert.equal((yield* taskOf(threadId)).reviewVerdict?.outcome, "pass");
    }),
  );

  it.effect("passes over an exhausted model and names every one when none is left", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, leadRun, childThreadId, childRun } = yield* startTask("exhausted", {
        fallbackModels: [selection(usageLimited), lastBackup],
      });
      yield* failRun(childThreadId, childRun.id, "usage_limit");
      yield* fallBack(childThreadId, childRun.id);
      const second = (yield* projection(childThreadId)).runs[1]!;
      assert.equal(second.modelSelection.model, lastBackup.model);
      yield* failRun(childThreadId, second.id, "provider_error");
      yield* fallBack(childThreadId, second.id);
      yield* orchestrator.recoverDelegatedTasks;

      const task = yield* taskOf(threadId);
      assert.equal(task.status, "failed");
      for (const { model } of [first, selection(usageLimited), lastBackup]) {
        assert.include(task.result!, `codex/${model}`);
      }
      assert.equal((yield* projection(childThreadId)).runs.length, 2);
      assert.equal(yield* wakeCount(threadId), 1);
      assert.equal(
        (yield* projection(threadId)).runs.find((run) => run.id === leadRun.id)!
          .delegatedCompletion!.delivery!.taskIds[0],
        task.id,
      );
    }),
  );

  it.effect("enqueues one fallback effect however often recovery sees the failed run", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const outbox = yield* EffectOutbox.EffectOutboxV2;
      const { threadId, childThreadId, childRun } = yield* startTask("recovery");
      yield* failRun(childThreadId, childRun.id, "provider_error");
      // Before the effect exists, between its enqueue and its run, and after it ran.
      yield* orchestrator.recoverDelegatedTasks;
      yield* orchestrator.recoverDelegatedTasks;
      const effect = yield* outbox.get(delegatedTaskFallbackEffectId(childRun.id));
      assert.isTrue(effect._tag === "Some" && effect.value.status === "pending");
      assert.isNull((yield* taskOf(threadId)).result);
      yield* runDelegatedTaskFallback({ childThreadId, runId: childRun.id, pause: false });
      // While the backup's run is still starting.
      yield* orchestrator.recoverDelegatedTasks;
      assert.equal((yield* projection(childThreadId)).runs.length, 2);
      assert.isNull((yield* taskOf(threadId)).result);
    }),
  );

  it.effect("cancels once while a switch is pending", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, task, childThreadId, childRun } = yield* startTask("cancel");
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* orchestrator.recoverDelegatedTasks;
      yield* orchestrator.cancelDelegatedTask({
        parentThreadId: threadId,
        taskId: task.id,
        command: {
          type: "thread.stop",
          commandId: CommandId.make("cancel:pending"),
          threadId: childThreadId,
        },
        stopDescendants: () => Effect.void,
      });
      yield* runDelegatedTaskFallback({ childThreadId, runId: childRun.id, pause: false });
      yield* orchestrator.recoverDelegatedTasks;
      assert.equal((yield* taskOf(threadId)).status, "interrupted");
      assert.equal((yield* projection(childThreadId)).runs.length, 1);
    }),
  );

  it.effect("switches a run paused on a usage limit, and leaves it paused without backups", () =>
    Effect.gen(function* () {
      for (const key of ["paused", "paused-alone"] as const) {
        const { threadId, childThreadId, childRun } = yield* startTask(key, {
          fallbackModels: key === "paused" ? [backup] : [selection(usageLimited)],
        });
        yield* pauseRun(childThreadId, childRun.id);
        yield* runDelegatedTaskFallback({ childThreadId, runId: childRun.id, pause: true });
        const interrupted = (yield* projection(childThreadId)).turnItems.some(
          (item) => item.type === "run_interrupt_request",
        );
        assert.equal(interrupted, key === "paused");
        if (!interrupted) continue;
        yield* writeRunStatus(childThreadId, childRun.id, "interrupted");
        yield* fallBack(childThreadId, childRun.id);
        assert.equal((yield* taskOf(threadId)).model, backup.model);
        assert.equal((yield* projection(childThreadId)).runs.length, 2);
      }
    }),
  );

  it.effect("lets a user stop a paused run that is being switched", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, childThreadId, childRun } = yield* startTask("paused-stop");
      yield* pauseRun(childThreadId, childRun.id);
      yield* runDelegatedTaskFallback({ childThreadId, runId: childRun.id, pause: true });
      yield* orchestrator.dispatch({
        type: "run.interrupt",
        commandId: CommandId.make("interrupt:after-pause"),
        threadId: childThreadId,
        runId: childRun.id,
      });
      const requests = (yield* projection(childThreadId)).turnItems.filter(
        (item) => item.type === "run_interrupt_request",
      );
      assert.equal(requests.length, 1);
      assert.notEqual(
        requests[0]!.type === "run_interrupt_request" && requests[0]!.message,
        MODEL_FALLBACK_INTERRUPT_REASON,
      );
      yield* writeRunStatus(childThreadId, childRun.id, "interrupted");
      yield* fallBack(childThreadId, childRun.id);
      assert.equal((yield* taskOf(threadId)).status, "interrupted");
      assert.equal((yield* projection(childThreadId)).runs.length, 1);
    }),
  );

  it.effect("resends a backup's starting run after a restart instead of starting another", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const recovery = yield* ProviderRuntimeRecoveryService.ProviderRuntimeRecoveryService;
      const outbox = yield* EffectOutbox.EffectOutboxV2;
      const { threadId, childThreadId, childRun } = yield* startTask("restart-starting");
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* fallBack(childThreadId, childRun.id);
      yield* recovery.recover;
      yield* orchestrator.recoverDelegatedTasks;
      const child = yield* projection(childThreadId);
      assert.equal(child.runs.length, 2);
      assert.equal(child.runs[1]!.status, "starting");
      assert.isNull((yield* taskOf(threadId)).result);
      const starts = (yield* outbox.listByCommandId(
        CommandId.make(`command:delegated-task-fallback:${childRun.id}`),
      )).filter((effect) => effect.status === "pending");
      assert.isAbove(starts.length, 0);
    }),
  );

  it.effect("does not auto-resume a task whose backups ran out", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { childThreadId, childRun } = yield* startTask("no-resume");
      yield* failRun(childThreadId, childRun.id, "usage_limit");
      yield* fallBack(childThreadId, childRun.id);
      const last = (yield* projection(childThreadId)).runs[1]!;
      yield* failRun(childThreadId, last.id, "usage_limit");
      yield* fallBack(childThreadId, last.id);
      yield* orchestrator.autoArmLimitRecovery({
        commandId: CommandId.make("arm:no-resume"),
        threadId: childThreadId,
        limitRecovery: { runId: last.id, resetAt: RESET_AT, autoResume: true },
      });
      assert.isFalse((yield* projection(childThreadId)).thread.limitRecovery?.autoResume);
    }),
  );

  it.effect("follows up on the model that worked, with no backups", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, childThreadId, childRun } = yield* startTask("followup");
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* fallBack(childThreadId, childRun.id);
      const run = (yield* projection(childThreadId)).runs[1]!;
      yield* writeRunStatus(childThreadId, run.id, "completed");
      yield* orchestrator.recoverDelegatedTasks;
      yield* orchestrator.dispatch({
        type: "message.dispatch",
        commandId: CommandId.make("followup:message"),
        threadId: childThreadId,
        senderThreadId: threadId,
        messageId: MessageId.make("followup:message"),
        text: "One more thing",
        attachments: [],
        dispatchMode: { type: "start_immediately" },
        createdBy: "agent",
        creationSource: "mcp",
      });
      const followUp = (yield* projection(threadId)).subagents[1]!;
      assert.equal(followUp.model, backup.model);
      assert.isUndefined(followUp.fallbackModels);
      assert.isUndefined(followUp.modelAttempts);
    }),
  );

  it.effect("queues the switch from the pause notice alone", () =>
    Effect.gen(function* () {
      const outbox = yield* EffectOutbox.EffectOutboxV2;
      const { childThreadId, childRun } = yield* startTask("pause-notice");
      yield* pauseRun(childThreadId, childRun.id);
      const effectId = `${delegatedTaskFallbackEffectId(childRun.id)}:pause`;
      // Woken by each enqueue, so this waits for the reaction without sleeping.
      while ((yield* outbox.get(effectId))._tag === "None") yield* outbox.awaitAvailable;
    }),
  );

  it.effect("starts no backup once the lead is stopped", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, childThreadId, childRun } = yield* startTask("lead-stop");
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* orchestrator.recoverDelegatedTasks;
      yield* orchestrator.dispatch({
        type: "thread.stop",
        commandId: CommandId.make("stop:lead"),
        threadId,
      });
      // As the lead's stop does for each child.
      yield* orchestrator.dispatch({
        type: "thread.stop",
        commandId: CommandId.make("stop:lead:child"),
        threadId: childThreadId,
      });
      yield* runDelegatedTaskFallback({ childThreadId, runId: childRun.id, pause: false });
      yield* orchestrator.recoverDelegatedTasks;
      assert.equal((yield* projection(childThreadId)).runs.length, 1);
      const task = yield* taskOf(threadId);
      assert.isNotNull(task.result);
      assert.equal(task.status, "interrupted");
    }),
  );

  it.effect("lets a stop win after a paused run settled and before its backup starts", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, childThreadId, childRun } = yield* startTask("stop-settled");
      yield* pauseRun(childThreadId, childRun.id);
      yield* runDelegatedTaskFallback({ childThreadId, runId: childRun.id, pause: true });
      yield* writeRunStatus(childThreadId, childRun.id, "interrupted");
      yield* orchestrator.dispatch({
        type: "thread.stop",
        commandId: CommandId.make("stop:settled"),
        threadId: childThreadId,
      });
      yield* fallBack(childThreadId, childRun.id);
      assert.equal((yield* projection(childThreadId)).runs.length, 1);
      assert.equal((yield* taskOf(threadId)).status, "interrupted");
    }),
  );

  it.effect("stops a backup that has just started", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, childThreadId, childRun } = yield* startTask("stop-backup", {
        fallbackModels: [backup, lastBackup],
      });
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* fallBack(childThreadId, childRun.id);
      yield* orchestrator.dispatch({
        type: "thread.stop",
        commandId: CommandId.make("stop:backup"),
        threadId: childThreadId,
      });
      yield* orchestrator.recoverDelegatedTasks;
      const runs = (yield* projection(childThreadId)).runs;
      assert.equal(runs.length, 2);
      assert.equal(runs[1]!.status, "interrupted");
      assert.equal((yield* taskOf(threadId)).status, "interrupted");
    }),
  );

  it.effect("does not settle from an earlier model when a later backup never started", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const eventSink = yield* EventSink.EventSinkV2;
      const { threadId, childThreadId, childRun } = yield* startTask("unstarted", {
        fallbackModels: [backup, lastBackup],
      });
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* fallBack(childThreadId, childRun.id);
      const second = (yield* projection(childThreadId)).runs[1]!;
      yield* failRun(childThreadId, second.id, "provider_error");
      yield* fallBack(childThreadId, second.id);
      const third = (yield* projection(childThreadId)).runs[2]!;
      yield* eventSink.write({
        events: [
          {
            id: EventId.make(`run:${third.id}:unstarted`),
            type: "run.updated",
            threadId: childThreadId,
            runId: third.id,
            providerInstanceId: third.providerInstanceId,
            occurredAt: yield* DateTime.now,
            payload: { ...third, status: "cancelled", completedAt: yield* DateTime.now },
          },
        ],
      });
      yield* orchestrator.recoverDelegatedTasks;
      assert.equal((yield* taskOf(threadId)).status, "cancelled");
    }),
  );

  it.effect("switches to a model only the folder's config lists", () =>
    Effect.gen(function* () {
      const { childThreadId, childRun } = yield* startTask("folder-model", {
        fallbackModels: [selection(folderModel)],
        worktreePath,
      });
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* fallBack(childThreadId, childRun.id);
      const runs = (yield* projection(childThreadId)).runs;
      assert.equal(runs[1]?.modelSelection.model, folderModel);
    }),
  );
});

/** Runs everything queued through the real worker; the provider-facing services do nothing. */
const drainEffects = (overrides?: Partial<ThreadManagementService.ThreadManagementServiceShape>) =>
  Effect.gen(function* () {
    const settings = yield* ServerSettings.ServerSettingsService;
    const threads = yield* ThreadManagementService.ThreadManagementService;
    const unrelated = Layer.mergeAll(
      Layer.succeed(ServerSettings.ServerSettingsService, settings),
      Layer.mock(RunFinalizationService.RunFinalizationService)({
        finalize: () => Effect.void,
      }),
      Layer.mock(CheckpointRollbackService.CheckpointRollbackServiceV2)({}),
      Layer.mock(ProviderSessionManager.ProviderSessionManagerV2)({}),
      Layer.mock(ProviderTurnControlService.ProviderTurnControlServiceV2)({}),
      Layer.mock(ProviderTurnStartService.ProviderTurnStartServiceV2)({
        start: () => Effect.void,
      }),
      Layer.mock(RuntimeRequestService.RuntimeRequestServiceV2)({}),
      Layer.mock(ThreadTitleRegenerationService.ThreadTitleRegenerationService)({
        execute: () => Effect.void,
      }),
    );
    const worker = EffectWorker.layerWithOptions({ maxAttempts: 1 }).pipe(
      Layer.provide(
        // Fresh, or the harness's own executor, built on its partial services, is reused.
        Layer.fresh(EffectWorker.layerExecutor).pipe(
          Layer.provide(
            Layer.mergeAll(
              unrelated,
              Layer.succeed(ThreadManagementService.ThreadManagementService, {
                ...threads,
                ...overrides,
              }),
            ),
          ),
        ),
      ),
    );
    yield* EffectWorker.OrchestrationEffectWorkerV2.pipe(
      Effect.flatMap((effects) => effects.drain()),
      Effect.provide(worker),
    );
  });

it.layer(makeLayer())("delegated task model fallback through the effect worker", (it) => {
  it.effect("starts the backup from the queued effect", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const outbox = yield* EffectOutbox.EffectOutboxV2;
      const { threadId, childThreadId, childRun } = yield* startTask("worker");
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* orchestrator.recoverDelegatedTasks;
      yield* drainEffects();

      const effect = yield* outbox.get(delegatedTaskFallbackEffectId(childRun.id));
      assert.equal(effect._tag === "Some" ? effect.value.lastError : null, null);
      assert.equal(effect._tag === "Some" ? effect.value.status : null, "succeeded");
      assert.equal((yield* taskOf(threadId)).model, backup.model);
      assert.equal((yield* projection(childThreadId)).runs.length, 2);
    }),
  );

  it.effect("settles the task later when recording the last failure fails too", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const threads = yield* ThreadManagementService.ThreadManagementService;
      const { threadId, childThreadId, childRun } = yield* startTask("worker-unsettled");
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* orchestrator.recoverDelegatedTasks;
      const broken = new Orchestrator.OrchestratorProjectionError({ threadId });
      let settles = 0;
      const overrides: Partial<ThreadManagementService.ThreadManagementServiceShape> = {
        getThreadRecords: () => Effect.fail(broken),
        applyDelegatedTaskFallback: (input) =>
          settles++ === 0 ? Effect.fail(broken) : threads.applyDelegatedTaskFallback(input),
      };
      yield* drainEffects(overrides);
      assert.isNull((yield* taskOf(threadId)).result);
      yield* TestClock.adjust("1 minute");
      yield* drainEffects(overrides);
      assert.equal((yield* taskOf(threadId)).status, "failed");
    }),
  );

  it.effect("gives up on a switch it can never record, so the thread's later work can run", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const outbox = yield* EffectOutbox.EffectOutboxV2;
      const { threadId, childThreadId, childRun } = yield* startTask("worker-stuck");
      yield* failRun(childThreadId, childRun.id, "provider_error");
      yield* orchestrator.recoverDelegatedTasks;
      const broken = new Orchestrator.OrchestratorProjectionError({ threadId });
      for (let attempt = 0; attempt < 12; attempt++) {
        yield* drainEffects({
          getThreadRecords: () => Effect.fail(broken),
          applyDelegatedTaskFallback: () => Effect.fail(broken),
        });
        yield* TestClock.adjust("1 minute");
      }
      const effect = yield* outbox.get(delegatedTaskFallbackEffectId(childRun.id));
      assert.equal(effect._tag === "Some" ? effect.value.status : null, "failed");
    }),
  );

  it.effect.each([
    "assistant_message",
    "user_input_request",
    "approval_request",
    "secret_request",
    "todo_list",
    "proposed_plan",
    "compaction",
  ] as const)("does not take a run that resumed with a %s for a paused one", (type) =>
    Effect.gen(function* () {
      const { childThreadId, childRun } = yield* startTask(`resumed-${type}`);
      yield* pauseRun(childThreadId, childRun.id);
      const { runs, turnItems } = yield* projection(childThreadId);
      const run = runs.find((candidate) => candidate.id === childRun.id)!;
      const notice = turnItems.find((item) => item.type === "system_notice")!;
      const resumed = {
        ...notice,
        type,
        ordinal: notice.ordinal + 1,
      } as unknown as typeof notice;
      assert.isTrue(pausedOnUsageLimit(run, turnItems));
      assert.isFalse(pausedOnUsageLimit(run, [...turnItems, resumed]));
    }),
  );

  it.effect.each([
    { interrupted: true, resume: true },
    { interrupted: true, resume: false },
    { interrupted: false, resume: true },
    { interrupted: false, resume: false },
  ])(
    "switches a paused run once after a restart (interrupted $interrupted, resume $resume)",
    ({ interrupted, resume }) =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const recovery = yield* ProviderRuntimeRecoveryService.ProviderRuntimeRecoveryService;
        const settings = yield* ServerSettings.ServerSettingsService;
        const eventSink = yield* EventSink.EventSinkV2;
        yield* settings.updateSettings({ continueThreadsAfterServerUpdate: resume });
        const key = `paused-restart-${interrupted}-${resume}`;
        const { threadId, childThreadId, childRun } = yield* startTask(key);
        yield* pauseRun(childThreadId, childRun.id);
        if (interrupted) {
          yield* runDelegatedTaskFallback({ childThreadId, runId: childRun.id, pause: true });
        }
        // The continuation a clean shutdown queues ahead of time.
        yield* eventSink.writeWithEffects({
          events: [],
          effects: [
            {
              id: `effect:restart-continuation:${childRun.id}`,
              commandId: CommandId.make(`command:restart-prepare:${childRun.id}`),
              threadId: childThreadId,
              request: { type: "provider-runtime.continue", sourceRunId: childRun.id },
            },
          ],
        });
        yield* recovery.recover;
        yield* orchestrator.recoverDelegatedTasks;
        yield* drainEffects();
        yield* orchestrator.recoverDelegatedTasks;
        yield* drainEffects();

        const runs = (yield* projection(childThreadId)).runs;
        assert.deepEqual(
          runs.map((run) => run.modelSelection.model),
          [first.model, backup.model],
        );
        assert.equal((yield* taskOf(threadId)).model, backup.model);
        assert.isNull((yield* taskOf(threadId)).result);
      }),
  );

  it.effect.each(["fails", "crashes"] as const)(
    "settles the task when the last attempt %s",
    (how) =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const { threadId, childThreadId, childRun } = yield* startTask(`worker-${how}`);
        yield* failRun(childThreadId, childRun.id, "provider_error");
        yield* orchestrator.recoverDelegatedTasks;
        const broken = new Orchestrator.OrchestratorProjectionError({ threadId });
        yield* drainEffects({
          getThreadRecords: () => (how === "fails" ? Effect.fail(broken) : Effect.die(broken)),
        });

        const task = yield* taskOf(threadId);
        assert.equal(task.status, "failed");
        assert.include(task.result!, `codex/${first.model}`);
        assert.equal((yield* projection(childThreadId)).runs.length, 1);
      }),
  );
});
