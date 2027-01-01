import * as NodeCrypto from "@effect/platform-node/NodeCrypto";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { assert, it } from "@effect/vitest";
import {
  type AgentTeam,
  AgentTeamId,
  CommandId,
  EnvironmentId,
  EventId,
  MessageId,
  NodeId,
  ProjectId,
  ProviderDriverKind,
  ProviderInstanceId,
  ProviderSessionId,
  ProviderThreadId,
  ProviderTurnId,
  type RunId,
  RuntimeRequestId,
  ScheduledTaskId,
  ThreadId,
  type OrchestrationV2Subagent,
} from "@t3tools/contracts";
import type * as ProviderAdapter from "@t3tools/provider-core/server/ProviderAdapter";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import { TestClock } from "effect/testing";

import * as IdAllocator from "@t3tools/provider-core/server/IdAllocator";
import * as ServerConfig from "../config.ts";
import * as ServerSettings from "../serverSettings.ts";
import * as SqlitePersistence from "../persistence/Sqlite.ts";
import * as ProviderInstanceRegistry from "../provider/ProviderInstanceRegistry.ts";
import * as GitVcsDriver from "../vcs/GitVcsDriver.ts";
import { CodexProviderCapabilitiesV2 } from "./Adapters/CodexAdapterV2.ts";
import * as CommandReceiptStore from "./CommandReceiptStore.ts";
import * as EventSink from "./EventSink.ts";
import * as EventStore from "./EventStore.ts";
import * as Orchestrator from "./Orchestrator.ts";
import * as ProjectionStore from "./ProjectionStore.ts";
import * as ProviderAdapterRegistry from "./ProviderAdapterRegistry.ts";
import * as ProviderEventIngestor from "./ProviderEventIngestor.ts";
import * as ProviderRuntimeRecoveryService from "./ProviderRuntimeRecoveryService.ts";
import * as ThreadCommandExecutor from "./ThreadCommandExecutor.ts";
import * as ProviderReplayHarness from "./testkit/ProviderReplayHarness.ts";
import { UserOnlyRequestAnswerAllowed } from "./UserOnlyRequestAnswer.ts";

const instanceId = ProviderInstanceId.make("codex");
const modelSelection = { instanceId, model: "gpt-5" };
const teamId = AgentTeamId.make("team-1");
const team2Id = AgentTeamId.make("team-2");
const teamToggleId = AgentTeamId.make("team-toggle");
const teamNoApprovalId = AgentTeamId.make("team-no-approval");
const team: AgentTeam = {
  name: "Core",
  lead: modelSelection,
  roles: {
    research: { modelSelection },
    plan: { modelSelection },
    implementation: { modelSelection },
    review: { modelSelection },
    advisor: { modelSelection },
  },
  flow: "auto",
  steps: ["research", "plan", "implementation", "review"],
  planApproval: true,
  maxParallel: 2,
  maxReviewRounds: 2,
};
const team2: AgentTeam = { ...team, name: "Other" };
const teamToggle: AgentTeam = { ...team, name: "Toggle", planApproval: true };
const teamNoApproval: AgentTeam = { ...team, name: "Fast", planApproval: false };

const adapter = {
  instanceId,
  driver: ProviderDriverKind.make("codex"),
  getCapabilities: () => Effect.succeed(CodexProviderCapabilitiesV2),
  planSelectionTransition: () => Effect.succeed({ type: "apply_on_next_turn" as const }),
  openSession: () => Effect.die("No provider process needed for team brief gate tests"),
} as ProviderAdapter.ProviderAdapterV2["Service"];

const makeLayer = (agentTeams: Record<string, AgentTeam>) => {
  const layerDatabase = SqlitePersistence.layerMemory;
  const layerSettings = ServerSettings.layerTest({ agentTeams }).pipe(Layer.orDie);
  const layerStores = Layer.mergeAll(
    EventStore.layer,
    ProjectionStore.layer,
    CommandReceiptStore.layer,
  ).pipe(Layer.provide(layerDatabase));
  const layerReplay = ProviderReplayHarness.layerWithRegistry(
    { name: "team-brief-gate" },
    ProviderAdapterRegistry.layerFromAdapters([adapter]),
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
          Layer.provide(ServerConfig.layerTest(process.cwd(), { prefix: "team-brief-gate-git-" })),
          Layer.provide(Layer.mergeAll(NodeServices.layer, NodeCrypto.layer)),
        ),
      ),
    ),
  );
  return Layer.mergeAll(
    layerDatabase,
    layerSettings,
    layerStores,
    layerReplay,
    layerIngestor,
    ProviderRuntimeRecoveryService.layer.pipe(
      Layer.provide(Layer.mergeAll(layerReplay, layerSettings, IdAllocator.layer, layerStores)),
    ),
  );
};

const startParentWithActiveRun = (
  threadId: ThreadId,
  options?: { readonly agentTeamId?: AgentTeamId },
) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    yield* orchestrator.dispatch({
      type: "thread.create",
      commandId: CommandId.make(`create:${threadId}`),
      threadId,
      projectId: ProjectId.make("project:team-brief-gate"),
      title: "Lead",
      modelSelection,
      runtimeMode: "full-access",
      interactionMode: "default",
      ...(options?.agentTeamId === undefined ? {} : { agentTeamId: options.agentTeamId }),
      branch: null,
      worktreePath: null,
      createdBy: "user",
      creationSource: "web",
    });
    yield* orchestrator.dispatch({
      type: "message.dispatch",
      commandId: CommandId.make(`msg:${threadId}`),
      threadId,
      messageId: MessageId.make(`message:${threadId}`),
      text: "Please handle this.",
      attachments: [],
      modelSelection,
      dispatchMode: { type: "start_immediately" },
      createdBy: "user",
      creationSource: "web",
    });
    const projection = yield* orchestrator.getThreadProjection(threadId);
    const run = projection.runs[0]!;
    return { runId: run.id, nodeId: run.rootNodeId! };
  });

const recordBrief = (
  threadId: ThreadId,
  commandId: string,
  overrides?: {
    readonly goal?: string;
    readonly doneWhen?: ReadonlyArray<string>;
    readonly limits?: string;
    readonly plan?: string;
  },
) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    return yield* orchestrator.dispatch({
      type: "team_brief.set",
      commandId: CommandId.make(commandId),
      threadId,
      goal: overrides?.goal ?? "Ship feature X",
      doneWhen: overrides?.doneWhen ?? ["Tests pass"],
      ...(overrides?.limits === undefined ? {} : { limits: overrides.limits }),
      ...(overrides?.plan === undefined ? {} : { plan: overrides.plan }),
    });
  });

const delegate = (input: {
  readonly commandId: string;
  readonly parentThreadId: ThreadId;
  readonly parentRunId: RunId;
  readonly parentNodeId: NodeId;
  readonly task: string;
  readonly role?:
    | "implementation"
    | "research"
    | "plan"
    | "review"
    | "advisor"
    | "design"
    | "test"
    | "general";
  readonly access?: "read-only";
  readonly fallbackModels?: ReadonlyArray<typeof modelSelection>;
  readonly modelAttempts?: OrchestrationV2Subagent["modelAttempts"];
}) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    return yield* orchestrator.dispatch({
      type: "delegated_task.request",
      commandId: CommandId.make(input.commandId),
      parentThreadId: input.parentThreadId,
      parentRunId: input.parentRunId,
      parentNodeId: input.parentNodeId,
      task: input.task,
      ...(input.role === undefined ? {} : { role: input.role }),
      ...(input.access === undefined ? {} : { access: input.access }),
      modelSelection,
      ...(input.fallbackModels === undefined ? {} : { fallbackModels: input.fallbackModels }),
      ...(input.modelAttempts === undefined ? {} : { modelAttempts: input.modelAttempts }),
      runtimeMode: "full-access",
      interactionMode: "default",
      completionWake: "always",
      createdBy: "agent",
      creationSource: "mcp",
    });
  });

const finishSubagent = (parentThreadId: ThreadId, subagentId: NodeId) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const eventSink = yield* EventSink.EventSinkV2;
    const projection = yield* orchestrator.getThreadProjection(parentThreadId);
    const subagent = projection.subagents.find((entry) => entry.id === subagentId)!;
    const now = yield* DateTime.now;
    yield* eventSink.write({
      events: [
        {
          id: EventId.make(`finish:${subagentId}`),
          type: "subagent.updated",
          threadId: parentThreadId,
          ...(subagent.runId === null ? {} : { runId: subagent.runId }),
          nodeId: subagent.id,
          driver: subagent.driver,
          providerInstanceId: subagent.providerInstanceId,
          occurredAt: now,
          payload: { ...subagent, status: "completed", completedAt: now, updatedAt: now },
        },
      ],
    });
  });

const finishRun = (
  threadId: ThreadId,
  runId: RunId,
  status: "completed" | "cancelled" | "failed" | "rolled_back",
) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const eventSink = yield* EventSink.EventSinkV2;
    const projection = yield* orchestrator.getThreadProjection(threadId);
    const run = projection.runs.find((candidate) => candidate.id === runId)!;
    const now = yield* DateTime.now;
    yield* eventSink.write({
      events: [
        {
          id: EventId.make(`run:${runId}:${status}:${DateTime.toEpochMillis(now)}`),
          type: "run.updated",
          threadId,
          runId,
          providerInstanceId: run.providerInstanceId,
          occurredAt: now,
          // A run that completes has started; settlement orders continuations by it.
          payload: {
            ...run,
            ...(status === "completed" ? { startedAt: run.startedAt ?? now } : {}),
            status,
            completedAt: now,
          },
        },
      ],
    });
  });

const startNextRun = (threadId: ThreadId, key: string) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const before = new Set(
      (yield* orchestrator.getThreadProjection(threadId)).runs.map((run) => run.id),
    );
    yield* orchestrator.dispatch({
      type: "message.dispatch",
      commandId: CommandId.make(`msg:${key}`),
      threadId,
      messageId: MessageId.make(`message:${key}`),
      text: key,
      attachments: [],
      modelSelection,
      dispatchMode: { type: "start_immediately" },
      createdBy: "user",
      creationSource: "web",
    });
    return (yield* orchestrator.getThreadProjection(threadId)).runs.find(
      (run) => !before.has(run.id),
    )!;
  });

const submit = (childThreadId: ThreadId, runId: RunId, ...statuses: ReadonlyArray<string>) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    yield* orchestrator.dispatch({
      type: "run.output.submit",
      commandId: CommandId.make(`submit:${runId}`),
      threadId: childThreadId,
      runId,
      value: {
        checks: Object.fromEntries(
          statuses.map((status, index) => [
            String(index + 1),
            { status, reason: `Reason ${index + 1}` },
          ]),
        ),
        findings: ["A finding"],
      },
    });
  });

// Recovery settles the task before it returns, whether or not the live reaction got there first.
const settle = (
  threadId: ThreadId,
  childThreadId: ThreadId,
  runId: RunId,
  status: "completed" | "cancelled" | "failed" = "completed",
) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    yield* finishRun(childThreadId, runId, status);
    yield* orchestrator.recoverDelegatedTasks;
    return (yield* orchestrator.getThreadProjection(threadId)).subagents[0]!;
  });

// Stands in for the continuation worker; the orchestrator writes the wake's text itself.
const wakeLead = (threadId: ThreadId, parentRunId: RunId) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const delivery = (yield* orchestrator.getThreadProjection(threadId)).runs.find(
      (run) => run.id === parentRunId,
    )!.delegatedCompletion!.delivery!;
    yield* orchestrator.dispatch({
      type: "message.dispatch",
      commandId: CommandId.make(`wake:${threadId}`),
      threadId,
      messageId: delivery.messageId,
      text: "A delegated task ended.",
      attachments: [],
      dispatchMode: { type: "queue_after_active" },
      delegatedCompletion: {
        parentRunId,
        generation: delivery.generation,
        taskIds: delivery.taskIds,
      },
      createdBy: "agent",
      creationSource: "server",
    });
    return (yield* orchestrator.getThreadProjection(threadId)).messages.find(
      (entry) => entry.id === delivery.messageId,
    )!;
  });

it.layer(
  makeLayer({
    [teamId]: team,
    [team2Id]: team2,
    [teamToggleId]: teamToggle,
    [teamNoApprovalId]: teamNoApproval,
  }),
)("TeamBriefGate", (it) => {
  it.effect("refuses team_brief.set without a team and records no rejected receipt", () =>
    Effect.gen(function* () {
      const receipts = yield* CommandReceiptStore.CommandReceiptStoreV2;
      const threadId = ThreadId.make("thread:no-team");
      yield* startParentWithActiveRun(threadId);
      const commandId = CommandId.make("brief:no-team");
      const error = yield* recordBrief(threadId, commandId).pipe(Effect.flip);
      assert.equal(error._tag, "OrchestratorTeamDelegationRefusedError");
      assert.equal(
        error.message,
        "This thread does not lead an agent team, so team_brief cannot be used here.",
      );
      assert.isTrue(Option.isNone(yield* receipts.getByCommandId(commandId)));
    }),
  );

  it.effect(
    "creates a new revisionId only when trimmed brief content changes and drops decision",
    () =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const eventSink = yield* EventSink.EventSinkV2;
        const threadId = ThreadId.make("thread:brief-rev");
        const { runId } = yield* startParentWithActiveRun(threadId, {
          agentTeamId: teamNoApprovalId,
        });

        const first = yield* recordBrief(threadId, "brief:1", {
          goal: "Ship feature X",
          doneWhen: ["Tests pass"],
          limits: "No mobile changes",
          plan: "Plan v1",
        });
        assert.equal(first.storedEvents.length, 1);
        assert.equal(first.storedEvents[0]?.event.type, "thread.metadata-updated");
        const brief1 = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;

        // Simulate an existing decision/pending request to verify edits clear them.
        const now = yield* DateTime.now;
        const threadWithDecision = (yield* orchestrator.getThreadProjection(threadId)).thread;
        yield* eventSink.write({
          events: [
            {
              id: EventId.make("decision:seed"),
              type: "thread.metadata-updated",
              threadId,
              providerInstanceId: instanceId,
              occurredAt: now,
              payload: {
                ...threadWithDecision,
                teamBrief: {
                  ...brief1,
                  pendingApprovalRequestId: RuntimeRequestId.make("req-1"),
                  decision: {
                    revisionId: brief1.revisionId,
                    status: "approved",
                    decidedAt: DateTime.formatIso(now),
                    teamId,
                    afterRunId: runId,
                  },
                },
              },
            },
          ],
        });

        const unchanged = yield* recordBrief(threadId, "brief:2", {
          goal: "  Ship feature X  ",
          doneWhen: [" Tests pass "],
          limits: "  No mobile changes ",
          plan: " Plan v1 ",
        });
        assert.equal(unchanged.storedEvents.length, 0);
        const afterUnchanged = (yield* orchestrator.getThreadProjection(threadId)).thread
          .teamBrief!;
        assert.equal(afterUnchanged.revisionId, brief1.revisionId);

        const changed = yield* recordBrief(threadId, "brief:3", {
          goal: "Ship feature X",
          doneWhen: ["Tests pass"],
          limits: "No mobile changes",
          plan: "Plan v2",
        });
        assert.equal(changed.storedEvents.length, 1);
        const brief2 = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;
        assert.notEqual(brief2.revisionId, brief1.revisionId);
        assert.isUndefined(brief2.pendingApprovalRequestId);
        assert.isUndefined(brief2.decision);
      }),
  );

  it.effect("refuses team roles without a brief with no rejected receipt, then allows retry", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const receipts = yield* CommandReceiptStore.CommandReceiptStoreV2;
      const threadId = ThreadId.make("thread:no-brief");
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
        agentTeamId: teamId,
      });
      const commandId = CommandId.make("delegate:before-brief");

      const refused = yield* delegate({
        commandId,
        parentThreadId: threadId,
        parentRunId: runId,
        parentNodeId: nodeId,
        role: "research",
        access: "read-only",
        task: "Find the entry point",
      }).pipe(Effect.flip);
      assert.equal(refused._tag, "OrchestratorTeamDelegationRefusedError");
      assert.equal(
        refused.message,
        'Record the team brief before delegating to the "research" role. Call team_brief with a goal and at least one doneWhen check first.',
      );
      assert.equal((yield* orchestrator.getThreadProjection(threadId)).subagents.length, 0);
      assert.isTrue(Option.isNone(yield* receipts.getByCommandId(commandId)));

      yield* recordBrief(threadId, "brief:retry-unlock", {
        goal: "Ship X",
        doneWhen: ["Tests pass"],
        limits: "No mobile",
        plan: "Secret plan text",
      });
      yield* delegate({
        commandId,
        parentThreadId: threadId,
        parentRunId: runId,
        parentNodeId: nodeId,
        role: "research",
        access: "read-only",
        task: "Find the entry point",
        fallbackModels: [modelSelection],
        modelAttempts: [
          {
            providerInstanceId: modelSelection.instanceId,
            model: "first",
            outcome: "skipped",
            reason: "Usage limit reached.",
          },
        ],
      });
      const projection = yield* orchestrator.getThreadProjection(threadId);
      assert.equal(projection.subagents.length, 1);
      const subagent = projection.subagents[0]!;
      assert.equal(subagent.role, "research");
      assert.deepEqual(subagent.fallbackModels, [modelSelection]);
      assert.equal(subagent.modelAttempts?.[0]?.model, "first");
      assert.equal(subagent.briefRevisionId, projection.thread.teamBrief?.revisionId);
      assert.include(subagent.prompt, "Goal: Ship X");
      assert.include(subagent.prompt, "- Tests pass");
      assert.include(subagent.prompt, "Limits: No mobile");
      assert.notInclude(subagent.prompt, "Secret plan text");
      assert.include(subagent.prompt, "Find the entry point");
      const child = yield* orchestrator.getThreadProjection(subagent.childThreadId!);
      assert.equal(child.thread.title, "Find the entry point");
      assert.isUndefined(child.thread.teamBrief);
      assert.isUndefined(child.thread.agentTeamId);
    }),
  );

  it.effect("enforces maxParallel and allows retry after a child finishes", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const receipts = yield* CommandReceiptStore.CommandReceiptStoreV2;
      const threadId = ThreadId.make("thread:max-parallel");
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
        agentTeamId: teamId,
      });
      yield* recordBrief(threadId, "brief:parallel");

      yield* delegate({
        commandId: "del:p1",
        parentThreadId: threadId,
        parentRunId: runId,
        parentNodeId: nodeId,
        role: "research",
        access: "read-only",
        task: "First read",
      });
      yield* delegate({
        commandId: "del:p2",
        parentThreadId: threadId,
        parentRunId: runId,
        parentNodeId: nodeId,
        role: "review",
        access: "read-only",
        task: "Second read",
      });

      const thirdCmd = CommandId.make("del:p3");
      const refused = yield* delegate({
        commandId: thirdCmd,
        parentThreadId: threadId,
        parentRunId: runId,
        parentNodeId: nodeId,
        role: "advisor",
        access: "read-only",
        task: "Third read",
      }).pipe(Effect.flip);
      assert.equal(refused._tag, "OrchestratorTeamDelegationRefusedError");
      assert.equal(
        refused.message,
        "This team allows at most 2 running children at once (2 currently running). Wait for a child to finish or cancel one before delegating another.",
      );
      assert.isTrue(Option.isNone(yield* receipts.getByCommandId(thirdCmd)));

      const firstSubagent = (yield* orchestrator.getThreadProjection(threadId)).subagents[0]!;
      yield* finishSubagent(threadId, firstSubagent.id);

      yield* delegate({
        commandId: thirdCmd,
        parentThreadId: threadId,
        parentRunId: runId,
        parentNodeId: nodeId,
        role: "advisor",
        access: "read-only",
        task: "Third read",
      });
      assert.equal((yield* orchestrator.getThreadProjection(threadId)).subagents.length, 3);
    }),
  );

  it.effect(
    "allows only one concurrent writer across any role and lets accepted writer retry",
    () =>
      Effect.gen(function* () {
        const receipts = yield* CommandReceiptStore.CommandReceiptStoreV2;
        const threadId = ThreadId.make("thread:one-writer");
        const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
          agentTeamId: teamNoApprovalId,
        });
        yield* recordBrief(threadId, "brief:writer");

        const [first, second] = yield* Effect.all(
          [
            delegate({
              commandId: "del:w1",
              parentThreadId: threadId,
              parentRunId: runId,
              parentNodeId: nodeId,
              role: "implementation",
              task: "Writer one",
            }).pipe(Effect.result),
            delegate({
              commandId: "del:w2",
              parentThreadId: threadId,
              parentRunId: runId,
              parentNodeId: nodeId,
              role: "general",
              task: "Writer two",
            }).pipe(Effect.result),
          ],
          { concurrency: "unbounded" },
        );

        const succeeded = [first, second].filter((result) => result._tag === "Success");
        const failed = [first, second].filter((result) => result._tag === "Failure");
        assert.equal(succeeded.length, 1);
        assert.equal(failed.length, 1);
        assert.equal(failed[0]!.failure._tag, "OrchestratorTeamDelegationRefusedError");
        assert.match(
          failed[0]!.failure.message,
          /^Only one child that can write may run at a time for this team \(currently running: "Writer (one|two)", task .+\)\. Wait for it to finish or cancel it before starting another\.$/,
        );

        const winnerCmd = first._tag === "Success" ? "del:w1" : "del:w2";
        const loserCmd = first._tag === "Failure" ? "del:w1" : "del:w2";
        assert.isTrue(Option.isNone(yield* receipts.getByCommandId(CommandId.make(loserCmd))));

        // Retrying the accepted writer returns its task and is not refused by its own child.
        const replay = yield* delegate({
          commandId: winnerCmd,
          parentThreadId: threadId,
          parentRunId: runId,
          parentNodeId: nodeId,
          role: winnerCmd === "del:w1" ? "implementation" : "general",
          task: winnerCmd === "del:w1" ? "Writer one" : "Writer two",
        });
        assert.isTrue(replay.replayed);
      }),
  );

  it.effect("holds a task outside the team's roles to the limits, but asks no brief of it", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const threadId = ThreadId.make("thread:other-role");
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
        agentTeamId: teamNoApprovalId,
      });
      const parent = { parentThreadId: threadId, parentRunId: runId, parentNodeId: nodeId };
      yield* delegate({ ...parent, commandId: "del:other", role: "general", task: "Anything" });
      const [other] = (yield* orchestrator.getThreadProjection(threadId)).subagents;
      assert.equal(other?.role, "general");
      assert.equal(other?.prompt, "Anything");
      assert.isUndefined(other?.briefRevisionId);

      yield* recordBrief(threadId, "brief:other");
      const refused = yield* delegate({
        ...parent,
        commandId: "del:other-writer",
        role: "implementation",
        task: "Build",
      }).pipe(Effect.flip);
      assert.include(refused.message, "Only one child that can write");
      // A reader may run beside the writer.
      yield* delegate({
        ...parent,
        commandId: "del:other-reader",
        role: "research",
        access: "read-only",
        task: "Read",
      });
    }),
  );

  it.effect(
    "counts a child once however many follow-ups it has, and a deleted one not at all",
    () =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const eventSink = yield* EventSink.EventSinkV2;
        const threadId = ThreadId.make("thread:followups");
        const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
          agentTeamId: teamNoApprovalId,
        });
        yield* recordBrief(threadId, "brief:followups");
        const parent = { parentThreadId: threadId, parentRunId: runId, parentNodeId: nodeId };
        const reader = {
          ...parent,
          role: "research",
          access: "read-only",
          task: "Read",
        } as const;
        const writer = { ...parent, role: "implementation", task: "Build" } as const;
        yield* delegate({ ...writer, commandId: "del:f1" });
        const first = (yield* orchestrator.getThreadProjection(threadId)).subagents[0]!;
        const followupId = NodeId.make("node:followup:f1");
        yield* eventSink.write({
          events: [
            {
              id: EventId.make("followup:f1"),
              type: "subagent.updated",
              threadId,
              runId,
              nodeId: followupId,
              driver: first.driver,
              providerInstanceId: first.providerInstanceId,
              occurredAt: yield* DateTime.now,
              payload: { ...first, id: followupId },
            },
          ],
        });
        // The team allows two, and one child is running.
        yield* delegate({ ...reader, commandId: "del:f2" });
        const refused = yield* delegate({ ...reader, commandId: "del:f3" }).pipe(Effect.flip);
        assert.include(refused.message, "(2 currently running)");

        yield* orchestrator.dispatch({
          type: "thread.delete",
          commandId: CommandId.make("delete:f1"),
          threadId: first.childThreadId!,
        });
        yield* delegate({ ...writer, commandId: "del:f4" });
      }),
  );

  it.effect("leaves threads without a team unchanged", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const threadId = ThreadId.make("thread:plain");
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId);
      for (const index of [1, 2, 3]) {
        yield* delegate({
          commandId: `del:plain-${index}`,
          parentThreadId: threadId,
          parentRunId: runId,
          parentNodeId: nodeId,
          role: "implementation",
          task: `Plain task ${index}`,
        });
      }
      const subagents = (yield* orchestrator.getThreadProjection(threadId)).subagents;
      assert.equal(subagents.length, 3);
      assert.isUndefined(subagents[0]?.briefRevisionId);
      assert.equal(subagents[0]?.prompt, "Plain task 1");
    }),
  );

  const attachNativeTurn = (
    threadId: ThreadId,
    providerThreadId: ProviderThreadId,
    providerSessionId: ProviderSessionId,
    runId: RunId,
    nativeTurnId: string,
    ordinal: number,
    turnStatus: "completed" | "running" = "completed",
  ) =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const eventSink = yield* EventSink.EventSinkV2;
      const projection = yield* orchestrator.getThreadProjection(threadId);
      const run = projection.runs.find((candidate) => candidate.id === runId)!;
      const attempt = projection.attempts.find(
        (candidate) => candidate.id === run.activeAttemptId,
      )!;
      const now = yield* DateTime.now;
      const driver = ProviderDriverKind.make("codex");
      const turnId = ProviderTurnId.make(`turn:${nativeTurnId}`);
      yield* eventSink.write({
        events: [
          {
            id: EventId.make(`pt:${providerThreadId}:${ordinal}:${turnStatus}`),
            type: "provider-thread.updated",
            threadId,
            providerInstanceId: modelSelection.instanceId,
            occurredAt: now,
            payload: {
              id: providerThreadId,
              driver,
              providerInstanceId: modelSelection.instanceId,
              providerSessionId,
              appThreadId: threadId,
              ownerNodeId: null,
              nativeThreadRef: { driver, nativeId: providerThreadId, strength: "strong" },
              nativeConversationHeadRef: null,
              status: turnStatus === "running" ? "active" : "idle",
              firstRunOrdinal: 1,
              lastRunOrdinal: ordinal,
              handoffIds: [],
              forkedFrom: null,
              createdAt: now,
              updatedAt: now,
            },
          },
          {
            id: EventId.make(`attempt:${nativeTurnId}:${turnStatus}`),
            type: "run-attempt.updated",
            threadId,
            runId,
            nodeId: run.rootNodeId!,
            providerInstanceId: modelSelection.instanceId,
            occurredAt: now,
            payload: {
              ...attempt,
              providerThreadId,
              providerTurnId: turnId,
              status: turnStatus,
              startedAt: now,
              completedAt: turnStatus === "running" ? null : now,
            },
          },
          {
            id: EventId.make(`pturn:${nativeTurnId}:${turnStatus}`),
            type: "provider-turn.updated",
            threadId,
            runId,
            nodeId: run.rootNodeId!,
            providerInstanceId: modelSelection.instanceId,
            occurredAt: now,
            payload: {
              id: turnId,
              providerThreadId,
              nodeId: run.rootNodeId!,
              runAttemptId: attempt.id,
              nativeTurnRef: { driver, nativeId: nativeTurnId, strength: "strong" },
              ordinal,
              status: turnStatus,
              startedAt: now,
              completedAt: turnStatus === "running" ? null : now,
            },
          },
          {
            id: EventId.make(`run-link:${nativeTurnId}:${turnStatus}`),
            type: "run.updated",
            threadId,
            runId,
            providerInstanceId: modelSelection.instanceId,
            occurredAt: now,
            payload: {
              ...run,
              providerThreadId,
              activeAttemptId: attempt.id,
              ...(turnStatus === "running" ? { status: "running" as const } : {}),
            },
          },
        ],
      });
    });

  it.effect(
    "enforces every planApproval gate message for writers while letting read-only roles run",
    () =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const receipts = yield* CommandReceiptStore.CommandReceiptStoreV2;
        const threadId = ThreadId.make("thread:approval-messages");
        const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
          agentTeamId: teamId,
        });
        const parent = { parentThreadId: threadId, parentRunId: runId, parentNodeId: nodeId };

        // 1. No brief (any non-read-only role, including general and implementation).
        for (const [cmd, role] of [
          ["del:no-brief-impl", "implementation"],
          ["del:no-brief-general", "general"],
          ["del:no-brief-none", undefined],
        ] as const) {
          const err = yield* delegate({
            ...parent,
            commandId: cmd,
            ...(role === undefined ? {} : { role }),
            task: "Write code",
          }).pipe(Effect.flip);
          assert.equal(err._tag, "OrchestratorTeamDelegationRefusedError");
          assert.equal(
            err.message,
            "This team requires plan approval before changing files. Call team_brief with a goal, at least one doneWhen check, and a plan, then wait for the user to approve it.",
          );
          assert.isTrue(Option.isNone(yield* receipts.getByCommandId(CommandId.make(cmd))));
        }

        // 2. Brief without a plan: writers refused, read-only allowed.
        yield* recordBrief(threadId, "brief:no-plan", {
          goal: "Ship feature",
          doneWhen: ["Tests pass"],
        });
        assert.isUndefined(
          (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief
            ?.pendingApprovalRequestId,
        );
        const noPlanErr = yield* delegate({
          ...parent,
          commandId: "del:no-plan-impl",
          role: "implementation",
          task: "Write code",
        }).pipe(Effect.flip);
        assert.equal(
          noPlanErr.message,
          "This team requires plan approval before changing files. Add a plan with team_brief and wait for the user to approve it.",
        );
        yield* delegate({
          ...parent,
          commandId: "del:no-plan-read",
          role: "research",
          access: "read-only",
          task: "Read files",
        });

        // 3. Brief with a plan opens a userOnly question tied to the current run; writers wait.
        const existingRunItemOrdinals = (yield* orchestrator.getThreadProjection(
          threadId,
        )).turnItems
          .filter((entry) => entry.runId === runId)
          .map((entry) => entry.ordinal);
        assert.isNotEmpty(existingRunItemOrdinals);
        yield* recordBrief(threadId, "brief:with-plan", {
          goal: "Ship feature",
          doneWhen: ["Tests pass"],
          limits: "Keep API stable",
          plan: "1. Edit a.ts\n2. Add tests",
        });
        const waitingProj = yield* orchestrator.getThreadProjection(threadId);
        const requestId = waitingProj.thread.teamBrief?.pendingApprovalRequestId;
        assert.isDefined(requestId);
        const request = waitingProj.runtimeRequests.find((entry) => entry.id === requestId)!;
        assert.equal(request.kind, "user_input");
        assert.equal(request.status, "pending");
        assert.equal(request.responseCapability.type, "message");
        assert.equal(request.userOnly, true);
        const node = waitingProj.nodes.find((entry) => entry.id === request.nodeId)!;
        assert.equal(node.runId, runId);
        const item = waitingProj.turnItems.find(
          (entry) => entry.type === "user_input_request" && entry.requestId === requestId,
        );
        assert.isDefined(item);
        assert.equal(item!.runId, runId);
        assert.isAbove(item!.ordinal, Math.max(...existingRunItemOrdinals));
        if (item!.type === "user_input_request") {
          assert.equal(item!.responseMode, "message");
          assert.equal(item!.questions.length, 1);
          assert.equal(item!.questions[0]?.id, "team_plan_approval");
          assert.equal(item!.questions[0]?.allowCustomAnswer, true);
          assert.include(item!.questions[0]?.question ?? "", "Goal: Ship feature");
          assert.include(item!.questions[0]?.question ?? "", "- Tests pass");
          assert.include(item!.questions[0]?.question ?? "", "Limits: Keep API stable");
          assert.include(item!.questions[0]?.question ?? "", "1. Edit a.ts\n2. Add tests");
          assert.deepEqual(
            item!.questions[0]?.options.map((opt) => ({ value: opt.value, label: opt.label })),
            [
              { value: "approve_plan", label: "Approve plan" },
              { value: "request_changes", label: "Request changes" },
            ],
          );
        }
        const shell = yield* (yield* ProjectionStore.ProjectionStoreV2).getThreadShell(threadId);
        assert.equal(shell?.pendingRuntimeRequest?.id, requestId);
        assert.equal(shell?.pendingRuntimeRequest?.userOnly, true);

        const waitingErr = yield* delegate({
          ...parent,
          commandId: "del:waiting-impl",
          role: "implementation",
          task: "Write code",
        }).pipe(Effect.flip);
        assert.equal(
          waitingErr.message,
          "Waiting for the user to approve the current plan before changing files. Wait for the user's response, or revise the plan with team_brief. Read-only roles can still run.",
        );
        yield* delegate({
          ...parent,
          commandId: "del:waiting-read",
          role: "plan",
          access: "read-only",
          task: "Refine notes",
        });

        // 4. An agent (without UserOnlyRequestAnswerAllowed) cannot answer the question.
        const agentErr = yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:agent-attempt"),
            threadId,
            requestId: requestId!,
            answers: { team_plan_approval: "approve_plan" },
          })
          .pipe(Effect.flip);
        assert.equal(agentErr.message, "Only the user can answer this request.");
        assert.isTrue(
          Option.isNone(yield* receipts.getByCommandId(CommandId.make("respond:agent-attempt"))),
        );

        // 5. Same content while question is really pending does nothing.
        const revId = waitingProj.thread.teamBrief!.revisionId;
        const noop = yield* recordBrief(threadId, "brief:same-waiting", {
          goal: "Ship feature",
          doneWhen: ["Tests pass"],
          limits: "Keep API stable",
          plan: "1. Edit a.ts\n2. Add tests",
        });
        assert.equal(noop.storedEvents.length, 0);
        const afterNoop = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;
        assert.equal(afterNoop.revisionId, revId);
        assert.equal(afterNoop.pendingApprovalRequestId, requestId);

        // 6. Request changes via question with custom feedback.
        yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:changes"),
            threadId,
            requestId: requestId!,
            answers: { team_plan_approval: ["request_changes", "Split step 1"] },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        const changesProj = yield* orchestrator.getThreadProjection(threadId);
        assert.isUndefined(changesProj.thread.teamBrief?.pendingApprovalRequestId);
        assert.equal(changesProj.thread.teamBrief?.decision?.status, "changes_requested");
        assert.equal(changesProj.thread.teamBrief?.decision?.feedback, "Split step 1");
        assert.isTrue(
          changesProj.messages.some(
            (msg) =>
              msg.text ===
              "The user asked for changes to the team plan:\n\nSplit step 1\n\nUpdate the brief with team_brief to ask again.",
          ),
        );
        const changesErr = yield* delegate({
          ...parent,
          commandId: "del:changes-impl",
          role: "implementation",
          task: "Write code",
        }).pipe(Effect.flip);
        assert.equal(
          changesErr.message,
          "The user asked for changes to the plan before changing files. Update the brief with team_brief and wait for approval.",
        );

        // 7. Re-calling same content after changes_requested opens a new question without new revision.
        yield* recordBrief(threadId, "brief:reask-after-changes", {
          goal: "Ship feature",
          doneWhen: ["Tests pass"],
          limits: "Keep API stable",
          plan: "1. Edit a.ts\n2. Add tests",
        });
        const reasked = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;
        assert.equal(reasked.revisionId, revId);
        assert.isDefined(reasked.pendingApprovalRequestId);
        assert.notEqual(reasked.pendingApprovalRequestId, requestId);

        // 8. Non-exact approval value does NOT approve (treated as request for changes).
        yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:not-exact"),
            threadId,
            requestId: reasked.pendingApprovalRequestId!,
            answers: { team_plan_approval: " approve_plan" },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        assert.equal(
          (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief?.decision?.status,
          "changes_requested",
        );

        // 9. Dismiss clears pending id, records no decision, wakes nobody.
        yield* recordBrief(threadId, "brief:for-dismiss", {
          goal: "Ship feature",
          doneWhen: ["Tests pass"],
          limits: "Keep API stable",
          plan: "1. Edit a.ts\n2. Add tests\n3. Verify",
        });
        const beforeDismiss = yield* orchestrator.getThreadProjection(threadId);
        const dismissMsgCount = beforeDismiss.messages.length;
        const dismissReqId = beforeDismiss.thread.teamBrief!.pendingApprovalRequestId!;
        yield* orchestrator.dispatch({
          type: "thread.user-input.dismiss",
          commandId: CommandId.make("dismiss:brief"),
          threadId,
          requestId: dismissReqId,
        });
        const afterDismiss = yield* orchestrator.getThreadProjection(threadId);
        assert.isUndefined(afterDismiss.thread.teamBrief?.pendingApprovalRequestId);
        assert.isUndefined(afterDismiss.thread.teamBrief?.decision);
        assert.equal(afterDismiss.messages.length, dismissMsgCount);
        const dismissedErr = yield* delegate({
          ...parent,
          commandId: "del:dismissed-impl",
          role: "implementation",
          task: "Write code",
        }).pipe(Effect.flip);
        assert.equal(
          dismissedErr.message,
          "The current plan is not approved. Call team_brief again to ask the user.",
        );

        // 10. Ask again without changing content, approve via exact approve_plan.
        yield* recordBrief(threadId, "brief:reask-after-dismiss", {
          goal: "Ship feature",
          doneWhen: ["Tests pass"],
          limits: "Keep API stable",
          plan: "1. Edit a.ts\n2. Add tests\n3. Verify",
        });
        const reasked2 = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;
        assert.equal(reasked2.revisionId, afterDismiss.thread.teamBrief!.revisionId);
        assert.isDefined(reasked2.pendingApprovalRequestId);
        yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:approve"),
            threadId,
            requestId: reasked2.pendingApprovalRequestId!,
            answers: { team_plan_approval: "approve_plan" },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        const approvedProj = yield* orchestrator.getThreadProjection(threadId);
        assert.isUndefined(approvedProj.thread.teamBrief?.pendingApprovalRequestId);
        assert.equal(approvedProj.thread.teamBrief?.decision?.status, "approved");
        assert.equal(approvedProj.thread.teamBrief?.decision?.afterRunId, runId);
        assert.isTrue(
          approvedProj.messages.some(
            (msg) =>
              msg.text ===
              "The user approved the team plan. You may now hand out work that changes files. Changing the brief would cancel this approval.",
          ),
        );
        assert.isFalse(approvedProj.runtimeRequests.some((entry) => entry.status === "pending"));

        // Same content while approved does nothing.
        const approvedNoop = yield* recordBrief(threadId, "brief:same-approved", {
          goal: "Ship feature",
          doneWhen: ["Tests pass"],
          limits: "Keep API stable",
          plan: "1. Edit a.ts\n2. Add tests\n3. Verify",
        });
        assert.equal(approvedNoop.storedEvents.length, 0);

        const noPlanRead = (yield* orchestrator.getThreadProjection(threadId)).subagents[0]!;
        yield* finishSubagent(threadId, noPlanRead.id);

        // Now writer delegation succeeds!
        yield* delegate({
          ...parent,
          commandId: "del:approved-impl",
          role: "implementation",
          task: "Write code",
        });
        assert.isTrue(
          (yield* orchestrator.getThreadProjection(threadId)).subagents.some(
            (sub) => sub.role === "implementation",
          ),
        );

        // Changed content voids approval and opens a new question.
        yield* recordBrief(threadId, "brief:changed-after-approve", {
          goal: "Ship feature Y",
          doneWhen: ["Tests pass"],
          plan: "1. New plan",
        });
        const voided = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;
        assert.isUndefined(voided.decision);
        assert.isDefined(voided.pendingApprovalRequestId);
      }),
  );

  it.effect(
    "answers through team_brief.answer with same state, wrong revision refusal, edits, and no open question",
    () =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const threadId = ThreadId.make("thread:answer-rpc");
        const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
          agentTeamId: teamId,
        });
        yield* recordBrief(threadId, "brief:rpc-1", {
          goal: "Initial goal",
          doneWhen: ["Check 1"],
          plan: "Step 1",
        });
        const rev1 = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;

        // Refused without user marker.
        const denied = yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:denied"),
            threadId,
            revisionId: rev1.revisionId,
            decision: "approve",
          })
          .pipe(Effect.flip);
        assert.equal(denied.message, "Only the user can answer this request.");

        // Refused on wrong revision.
        const wrongRev = yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:wrong-rev"),
            threadId,
            revisionId: "wrong-revision",
            decision: "approve",
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.include(wrongRev.message, "team brief changed");

        // Request changes with no feedback resolves open question and wakes with empty-details copy.
        yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:changes-empty"),
            threadId,
            revisionId: rev1.revisionId,
            decision: "request_changes",
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        const afterChanges = yield* orchestrator.getThreadProjection(threadId);
        assert.isUndefined(afterChanges.thread.teamBrief?.pendingApprovalRequestId);
        assert.equal(afterChanges.thread.teamBrief?.decision?.status, "changes_requested");
        assert.isFalse(afterChanges.runtimeRequests.some((r) => r.status === "pending"));
        assert.isTrue(
          afterChanges.messages.some(
            (msg) =>
              msg.text ===
              "The user asked for changes to the team plan but gave no details. Ask what to change.",
          ),
        );

        // Approve with edited brief when NO question is open creates a new revision and decision.
        yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:edit-approve"),
            threadId,
            revisionId: rev1.revisionId,
            decision: "approve",
            brief: {
              goal: "Edited goal",
              doneWhen: ["Edited check"],
              limits: "No breaking changes",
              plan: "Edited plan",
            },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        const afterEdit = yield* orchestrator.getThreadProjection(threadId);
        assert.notEqual(afterEdit.thread.teamBrief!.revisionId, rev1.revisionId);
        assert.equal(afterEdit.thread.teamBrief!.goal, "Edited goal");
        assert.equal(
          afterEdit.thread.teamBrief!.decision?.revisionId,
          afterEdit.thread.teamBrief!.revisionId,
        );
        assert.equal(afterEdit.thread.teamBrief!.decision?.status, "approved");
        assert.isTrue(
          afterEdit.messages.some(
            (msg) =>
              msg.text.startsWith("The user edited the team plan and approved it.") &&
              msg.text.includes("do not call team_brief") &&
              msg.text.includes("Goal: Edited goal") &&
              msg.text.includes("Edited plan"),
          ),
        );

        yield* delegate({
          commandId: "del:after-edit-approve",
          parentThreadId: threadId,
          parentRunId: runId,
          parentNodeId: nodeId,
          role: "implementation",
          task: "Proceed",
        });
      }),
  );

  it.effect(
    "settle cancels open approval question without decision or wake, and old question cannot approve newer revision",
    () =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const eventSink = yield* EventSink.EventSinkV2;
        const threadId = ThreadId.make("thread:settle-and-stale");
        const { runId } = yield* startParentWithActiveRun(threadId, {
          agentTeamId: teamId,
        });
        yield* finishRun(threadId, runId, "completed");

        yield* recordBrief(threadId, "brief:settle-1", {
          goal: "Goal A",
          doneWhen: ["Check A"],
          plan: "Plan A",
        });
        const beforeSettle = yield* orchestrator.getThreadProjection(threadId);
        const msgCount = beforeSettle.messages.length;
        const firstReqId = beforeSettle.thread.teamBrief!.pendingApprovalRequestId!;
        assert.isDefined(firstReqId);

        yield* orchestrator.dispatch({
          type: "thread.settle",
          commandId: CommandId.make("settle:thread"),
          threadId,
        });
        const afterSettle = yield* orchestrator.getThreadProjection(threadId);
        assert.isUndefined(afterSettle.thread.teamBrief?.pendingApprovalRequestId);
        assert.isUndefined(afterSettle.thread.teamBrief?.decision);
        assert.equal(afterSettle.messages.length, msgCount);
        const settledReq = yield* (yield* ProjectionStore.ProjectionStoreV2).getRuntimeRequest(
          threadId,
          firstReqId,
        );
        assert.equal(settledReq?.status, "resolved");

        // Changing content cancels the open question and opens a new one.
        yield* recordBrief(threadId, "brief:stale-1", {
          goal: "Goal B",
          doneWhen: ["Check B"],
          plan: "Plan B",
        });
        const revB = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;
        yield* recordBrief(threadId, "brief:stale-2", {
          goal: "Goal C",
          doneWhen: ["Check C"],
          plan: "Plan C",
        });
        const projC = yield* orchestrator.getThreadProjection(threadId);
        const oldReq = (yield* (yield* ProjectionStore.ProjectionStoreV2).getRuntimeRequest(
          threadId,
          revB.pendingApprovalRequestId!,
        ))!;
        assert.equal(oldReq.status, "cancelled");
        assert.isDefined(projC.thread.teamBrief?.pendingApprovalRequestId);

        // Even if an old question were somehow still pending, answering it cannot approve revC.
        yield* eventSink.write({
          events: [
            {
              id: EventId.make("force-stale-pending"),
              type: "runtime-request.updated",
              threadId,
              nodeId: oldReq.nodeId,
              occurredAt: yield* DateTime.now,
              payload: { ...oldReq, status: "pending", resolvedAt: null },
            },
          ],
        });
        const staleErr = yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:stale"),
            threadId,
            requestId: oldReq.id,
            answers: { team_plan_approval: "approve_plan" },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.equal(staleErr._tag, "OrchestratorDispatchError");
        assert.include(String(staleErr.cause), "no longer current");
        assert.isUndefined(
          (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief?.decision,
        );

        // If pendingApprovalRequestId points to a request that is no longer pending,
        // recording the same content opens a fresh question without a new revision.
        const currentProj = yield* orchestrator.getThreadProjection(threadId);
        const revC = currentProj.thread.teamBrief!;
        const currentReq = (yield* (yield* ProjectionStore.ProjectionStoreV2).getRuntimeRequest(
          threadId,
          revC.pendingApprovalRequestId!,
        ))!;
        yield* eventSink.write({
          events: [
            {
              id: EventId.make("force-current-cancelled"),
              type: "runtime-request.updated",
              threadId,
              nodeId: currentReq.nodeId,
              occurredAt: yield* DateTime.now,
              payload: { ...currentReq, status: "cancelled", resolvedAt: yield* DateTime.now },
            },
          ],
        });
        yield* recordBrief(threadId, "brief:reopen-stale-id", {
          goal: "Goal C",
          doneWhen: ["Check C"],
          plan: "Plan C",
        });
        const reopened = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;
        assert.equal(reopened.revisionId, revC.revisionId);
        assert.isDefined(reopened.pendingApprovalRequestId);
        assert.notEqual(reopened.pendingApprovalRequestId, revC.pendingApprovalRequestId);
      }),
  );

  it.effect(
    "survives turn end, Stop on a later turn, and restart; Stop on same turn lets lead ask again; rewinds via ProviderEventIngestor",
    () =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const ingestor = yield* ProviderEventIngestor.ProviderEventIngestorV2;
        const recovery = yield* ProviderRuntimeRecoveryService.ProviderRuntimeRecoveryService;
        const threadId = ThreadId.make("thread:restart-rewind");
        const providerThreadId = ProviderThreadId.make("pt:restart-rewind");
        const providerSessionId = ProviderSessionId.make("ps:restart-rewind");
        const driver = ProviderDriverKind.make("codex");
        const { runId: run1Id, nodeId } = yield* startParentWithActiveRun(threadId, {
          agentTeamId: teamId,
        });
        yield* recordBrief(threadId, "brief:restart-1", {
          goal: "Survive restart",
          doneWhen: ["Still pending"],
          plan: "Plan step",
        });
        const initialReqId = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!
          .pendingApprovalRequestId!;

        // Stop on the same turn cancels the question; the lead can ask again.
        yield* attachNativeTurn(
          threadId,
          providerThreadId,
          providerSessionId,
          run1Id,
          "native-1",
          1,
          "running",
        );
        yield* orchestrator.dispatch({
          type: "run.interrupt",
          commandId: CommandId.make("stop:same-turn"),
          threadId,
          runId: run1Id,
        });
        assert.equal(
          (yield* orchestrator.getThreadProjection(threadId)).runtimeRequests.find(
            (r) => r.id === initialReqId,
          )?.status,
          "cancelled",
        );
        yield* recordBrief(threadId, "brief:reask-after-stop", {
          goal: "Survive restart",
          doneWhen: ["Still pending"],
          plan: "Plan step",
        });
        const reqId = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!
          .pendingApprovalRequestId!;
        assert.notEqual(reqId, initialReqId);

        // End of turn leaves the question pending.
        yield* finishRun(threadId, run1Id, "completed");
        assert.equal(
          (yield* orchestrator.getThreadProjection(threadId)).runtimeRequests.find(
            (r) => r.id === reqId,
          )?.status,
          "pending",
        );

        // Restart while question is open: stays pending and answerable.
        yield* recovery.reconcile("startup");
        assert.equal(
          (yield* orchestrator.getThreadProjection(threadId)).runtimeRequests.find(
            (r) => r.id === reqId,
          )?.status,
          "pending",
        );

        // Second run completed + third run cancelled -> Stop on run2 leaves question open;
        // approving anchors to run2 (skipping cancelled run3).
        const run2 = yield* startNextRun(threadId, "run2");
        yield* attachNativeTurn(
          threadId,
          providerThreadId,
          providerSessionId,
          run2.id,
          "native-2",
          2,
          "running",
        );
        yield* orchestrator.dispatch({
          type: "run.interrupt",
          commandId: CommandId.make("stop:later-turn"),
          threadId,
          runId: run2.id,
        });
        assert.equal(
          (yield* orchestrator.getThreadProjection(threadId)).runtimeRequests.find(
            (r) => r.id === reqId,
          )?.status,
          "pending",
        );
        yield* finishRun(threadId, run2.id, "completed");
        const run3 = yield* startNextRun(threadId, "run3");
        yield* finishRun(threadId, run3.id, "cancelled");

        yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:after-restart"),
            threadId,
            requestId: reqId,
            answers: { team_plan_approval: "approve_plan" },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        assert.equal(
          (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief?.decision
            ?.afterRunId,
          run2.id,
        );

        // Restart after approval: approval stays valid.
        yield* recovery.reconcile("startup");
        const wakeRuns = (yield* orchestrator.getThreadProjection(threadId)).runs.filter(
          (r) => r.status !== "completed" && r.status !== "cancelled" && r.status !== "rolled_back",
        );
        for (const wakeRun of wakeRuns) {
          yield* finishRun(threadId, wakeRun.id, "completed");
        }
        const run4 = yield* startNextRun(threadId, "run4");
        yield* delegate({
          commandId: "del:after-restart-approved",
          parentThreadId: threadId,
          parentRunId: run4.id,
          parentNodeId: run4.rootNodeId!,
          role: "implementation",
          task: "Allowed after restart",
        });

        // Real ProviderEventIngestor rewind drops run2 (leaving run1); cancelled run3 stays
        // cancelled and approval is voided.
        const now = yield* DateTime.now;
        const makeProviderThread = (lastRunOrdinal: number) => ({
          id: providerThreadId,
          driver,
          providerInstanceId: modelSelection.instanceId,
          providerSessionId,
          appThreadId: threadId,
          ownerNodeId: null,
          nativeThreadRef: { driver, nativeId: providerThreadId, strength: "strong" as const },
          nativeConversationHeadRef: null,
          status: "idle" as const,
          firstRunOrdinal: 1,
          lastRunOrdinal,
          handoffIds: [],
          forkedFrom: null,
          createdAt: now,
          updatedAt: now,
        });
        yield* ingestor.ingestNormalized({
          providerSessionId,
          providerInstanceId: modelSelection.instanceId,
          threadId,
          runId: run4.id,
          event: {
            type: "provider_thread.updated",
            driver,
            providerThread: makeProviderThread(4),
            retainedNativeTurnIds: ["native-1"],
          },
        });
        const afterRewind1 = yield* orchestrator.getThreadProjection(threadId);
        assert.equal(afterRewind1.runs.find((r) => r.id === run2.id)?.status, "rolled_back");
        assert.equal(afterRewind1.runs.find((r) => r.id === run3.id)?.status, "cancelled");
        const voidAfterRun = yield* delegate({
          commandId: "del:after-run2-rollback",
          parentThreadId: threadId,
          parentRunId: run4.id,
          parentNodeId: run4.rootNodeId!,
          role: "implementation",
          task: "Should be refused",
        }).pipe(Effect.flip);
        assert.equal(
          voidAfterRun.message,
          "The current plan is not approved. Call team_brief again to ask the user.",
        );

        // Rewind while the question is STILL OPEN (tied to run4).
        yield* recordBrief(threadId, "brief:open-before-rewind", {
          goal: "Survive restart",
          doneWhen: ["Still pending"],
          plan: "Plan step",
        });
        const openReqId = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!
          .pendingApprovalRequestId!;
        const openItem = (yield* orchestrator.getThreadProjection(threadId)).turnItems.find(
          (entry) => entry.type === "user_input_request" && entry.requestId === openReqId,
        )!;
        assert.equal(openItem.runId, run4.id);

        yield* finishRun(threadId, run4.id, "completed");
        yield* attachNativeTurn(
          threadId,
          providerThreadId,
          providerSessionId,
          run4.id,
          "native-4",
          4,
        );
        const run5 = yield* startNextRun(threadId, "run5");
        yield* ingestor.ingestNormalized({
          providerSessionId,
          providerInstanceId: modelSelection.instanceId,
          threadId,
          runId: run5.id,
          event: {
            type: "provider_thread.updated",
            driver,
            providerThread: makeProviderThread(5),
            retainedNativeTurnIds: ["native-1"],
          },
        });
        assert.equal(
          (yield* orchestrator.getThreadProjection(threadId)).runs.find((r) => r.id === run4.id)
            ?.status,
          "rolled_back",
        );

        for (const [cmd, answers] of [
          ["respond:rewound-approve", { team_plan_approval: "approve_plan" }],
          ["respond:rewound-changes", { team_plan_approval: ["request_changes", "Edit"] }],
        ] as const) {
          const err = yield* orchestrator
            .dispatch({
              type: "runtime-request.respond",
              commandId: CommandId.make(cmd),
              threadId,
              requestId: openReqId,
              answers,
            })
            .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
          assert.equal(
            err.message,
            "You rewound past this plan. Send the lead a message to go on.",
          );
        }
        const rewoundCardErr = yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:rewound-card"),
            threadId,
            revisionId: (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!
              .revisionId,
            decision: "approve",
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.equal(
          rewoundCardErr.message,
          "You rewound past this plan. Send the lead a message to go on.",
        );

        const gateAfterOpenRewind = yield* delegate({
          commandId: "del:gate-after-open-rewind",
          parentThreadId: threadId,
          parentRunId: run5.id,
          parentNodeId: run5.rootNodeId!,
          role: "implementation",
          task: "Should ask again",
        }).pipe(Effect.flip);
        assert.equal(
          gateAfterOpenRewind.message,
          "The current plan is not approved. Call team_brief again to ask the user.",
        );

        // Recording the same content cancels the rewound request and asks anew on run5.
        yield* recordBrief(threadId, "brief:reask-after-open-rewind", {
          goal: "Survive restart",
          doneWhen: ["Still pending"],
          plan: "Plan step",
        });
        const reaskedProj = yield* orchestrator.getThreadProjection(threadId);
        const reaskReqId = reaskedProj.thread.teamBrief!.pendingApprovalRequestId!;
        assert.notEqual(reaskReqId, openReqId);
        assert.equal(
          reaskedProj.runtimeRequests.find((r) => r.id === openReqId)?.status,
          "cancelled",
        );
        yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:approve-reasked-run5"),
            threadId,
            requestId: reaskReqId,
            answers: { team_plan_approval: "approve_plan" },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        assert.equal(
          (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief?.decision
            ?.afterRunId,
          run5.id,
        );
        const writer = {
          commandId: "del:approved-after-rewind",
          parentThreadId: threadId,
          parentRunId: run5.id,
          parentNodeId: run5.rootNodeId!,
          role: "implementation",
          task: "Allowed again",
        } as const;
        // Only the earlier writer still holds it back, not the approval.
        const held = yield* delegate(writer).pipe(Effect.flip);
        assert.include(held.message, "Only one child that can write");
        assert.isDefined(nodeId);
      }),
  );

  it.effect(
    "refuses decline without user marker, clears on user decline, refuses approval without a plan or run, handles archive/delete, team switch, and planApproval toggle",
    () =>
      Effect.gen(function* () {
        const orchestrator = yield* Orchestrator.OrchestratorV2;
        const settings = yield* ServerSettings.ServerSettingsService;

        // 1. decision: "decline" on the question
        const declineThread = ThreadId.make("thread:decline-question");
        yield* startParentWithActiveRun(declineThread, { agentTeamId: teamId });
        yield* recordBrief(declineThread, "brief:decline", {
          goal: "Decline test",
          doneWhen: ["Checked"],
          plan: "1. Edit",
        });
        const declineBefore = yield* orchestrator.getThreadProjection(declineThread);
        const declineReqId = declineBefore.thread.teamBrief!.pendingApprovalRequestId!;
        const declineMsgCount = declineBefore.messages.length;
        const agentDeclineErr = yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("decline:agent"),
            threadId: declineThread,
            requestId: declineReqId,
            decision: "decline",
          })
          .pipe(Effect.flip);
        assert.equal(agentDeclineErr.message, "Only the user can answer this request.");
        yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("decline:user"),
            threadId: declineThread,
            requestId: declineReqId,
            decision: "decline",
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        const declineAfter = yield* orchestrator.getThreadProjection(declineThread);
        assert.isUndefined(declineAfter.thread.teamBrief?.pendingApprovalRequestId);
        assert.isUndefined(declineAfter.thread.teamBrief?.decision);
        assert.equal(declineAfter.messages.length, declineMsgCount);

        // 2. Approval without a plan, both ways; request_changes still allowed.
        const noPlanThread = ThreadId.make("thread:approve-no-plan");
        yield* startParentWithActiveRun(noPlanThread, { agentTeamId: teamId });
        yield* recordBrief(noPlanThread, "brief:no-plan-ans", {
          goal: "No plan yet",
          doneWhen: ["Checked"],
        });
        const noPlanRev = (yield* orchestrator.getThreadProjection(noPlanThread)).thread.teamBrief!
          .revisionId;
        const noPlanCardErr = yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:no-plan"),
            threadId: noPlanThread,
            revisionId: noPlanRev,
            decision: "approve",
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.equal(noPlanCardErr.message, "There is no plan to approve yet.");
        const noPlanEditErr = yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:no-plan-edit"),
            threadId: noPlanThread,
            revisionId: noPlanRev,
            decision: "approve",
            brief: { goal: "Still no plan", doneWhen: ["Checked"] },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.equal(noPlanEditErr.message, "There is no plan to approve yet.");
        // Question path with no plan on brief
        yield* recordBrief(noPlanThread, "brief:with-plan-then-strip", {
          goal: "No plan yet",
          doneWhen: ["Checked"],
          plan: "1. Temp plan",
        });
        const tempProj = yield* orchestrator.getThreadProjection(noPlanThread);
        const tempReqId = tempProj.thread.teamBrief!.pendingApprovalRequestId!;
        const { plan: _stripped, ...briefWithoutPlan } = tempProj.thread.teamBrief!;
        const eventSink = yield* EventSink.EventSinkV2;
        const now = yield* DateTime.now;
        yield* eventSink.write({
          events: [
            {
              id: EventId.make("strip-plan"),
              type: "thread.metadata-updated",
              threadId: noPlanThread,
              providerInstanceId: modelSelection.instanceId,
              occurredAt: now,
              payload: { ...tempProj.thread, teamBrief: briefWithoutPlan, updatedAt: now },
            },
          ],
        });
        const noPlanQuestionErr = yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:no-plan"),
            threadId: noPlanThread,
            requestId: tempReqId,
            answers: { team_plan_approval: "approve_plan" },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.equal(noPlanQuestionErr.message, "There is no plan to approve yet.");
        // Asking for changes without a plan stays possible.
        yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:changes-no-plan"),
            threadId: noPlanThread,
            revisionId: briefWithoutPlan.revisionId,
            decision: "request_changes",
            feedback: "Please add a plan",
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        assert.equal(
          (yield* orchestrator.getThreadProjection(noPlanThread)).thread.teamBrief?.decision
            ?.status,
          "changes_requested",
        );

        // 3. Approval with afterRunId null is refused.
        const noRunThread = ThreadId.make("thread:approve-no-run");
        const { runId: onlyRunId } = yield* startParentWithActiveRun(noRunThread, {
          agentTeamId: teamId,
        });
        yield* recordBrief(noRunThread, "brief:no-run", {
          goal: "No active run",
          doneWhen: ["Checked"],
          plan: "1. Edit",
        });
        const noRunRev = (yield* orchestrator.getThreadProjection(noRunThread)).thread.teamBrief!
          .revisionId;
        yield* finishRun(noRunThread, onlyRunId, "cancelled");
        const noRunErr = yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:no-run"),
            threadId: noRunThread,
            revisionId: noRunRev,
            decision: "approve",
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.equal(
          noRunErr.message,
          "You rewound past this plan. Send the lead a message to go on.",
        );
        assert.isUndefined(
          (yield* orchestrator.getThreadProjection(noRunThread)).thread.teamBrief?.decision,
        );

        // 4. Archive cancels open question and clears pendingApprovalRequestId; answering refused.
        const archiveThread = ThreadId.make("thread:archive-brief");
        yield* startParentWithActiveRun(archiveThread, { agentTeamId: teamId });
        yield* recordBrief(archiveThread, "brief:archive", {
          goal: "Archive me",
          doneWhen: ["Checked"],
          plan: "1. Edit",
        });
        const archiveBefore = (yield* orchestrator.getThreadProjection(archiveThread)).thread
          .teamBrief!;
        const archiveReqId = archiveBefore.pendingApprovalRequestId!;
        yield* orchestrator.dispatch({
          type: "thread.archive",
          commandId: CommandId.make("archive:brief-thread"),
          threadId: archiveThread,
        });
        const archiveAfter = yield* orchestrator.getThreadProjection(archiveThread);
        assert.isNotNull(archiveAfter.thread.archivedAt);
        assert.isUndefined(archiveAfter.thread.teamBrief?.pendingApprovalRequestId);
        assert.equal(
          archiveAfter.runtimeRequests.find((r) => r.id === archiveReqId)?.status,
          "resolved",
        );
        const ansArchivedErr = yield* orchestrator
          .dispatch({
            type: "team_brief.answer",
            commandId: CommandId.make("ans:archived"),
            threadId: archiveThread,
            revisionId: archiveBefore.revisionId,
            decision: "approve",
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.include(String(ansArchivedErr.cause), "is archived.");
        // Reopen request row artificially to confirm respond also refuses archived threads.
        const archReq = archiveAfter.runtimeRequests.find((r) => r.id === archiveReqId)!;
        yield* eventSink.write({
          events: [
            {
              id: EventId.make("reopen-archived-req"),
              type: "runtime-request.updated",
              threadId: archiveThread,
              nodeId: archReq.nodeId,
              occurredAt: now,
              payload: { ...archReq, status: "pending", resolvedAt: null },
            },
          ],
        });
        const respArchivedErr = yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("resp:archived"),
            threadId: archiveThread,
            requestId: archiveReqId,
            answers: { team_plan_approval: "approve_plan" },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true), Effect.flip);
        assert.include(String(respArchivedErr.cause), "is archived.");

        // 5. Team switch with open question (to another team and to null) and after approval.
        const switchThread = ThreadId.make("thread:team-switch");
        const { runId: switchRunId, nodeId: switchNodeId } = yield* startParentWithActiveRun(
          switchThread,
          { agentTeamId: teamId },
        );
        yield* recordBrief(switchThread, "brief:switch-1", {
          goal: "Switch test",
          doneWhen: ["Checked"],
          plan: "1. Edit",
        });
        const switchReq1 = (yield* orchestrator.getThreadProjection(switchThread)).thread.teamBrief!
          .pendingApprovalRequestId!;
        // Same team keeps question open.
        yield* orchestrator.dispatch({
          type: "thread.metadata.update",
          commandId: CommandId.make("switch:same"),
          threadId: switchThread,
          agentTeamId: teamId,
        });
        assert.equal(
          (yield* orchestrator.getThreadProjection(switchThread)).thread.teamBrief
            ?.pendingApprovalRequestId,
          switchReq1,
        );
        // Switch to another team cancels open question and clears pendingApprovalRequestId.
        yield* orchestrator.dispatch({
          type: "thread.metadata.update",
          commandId: CommandId.make("switch:to-team2"),
          threadId: switchThread,
          agentTeamId: team2Id,
        });
        const afterSwitch1 = yield* orchestrator.getThreadProjection(switchThread);
        assert.equal(afterSwitch1.thread.agentTeamId, team2Id);
        assert.isUndefined(afterSwitch1.thread.teamBrief?.pendingApprovalRequestId);
        assert.equal(
          afterSwitch1.runtimeRequests.find((r) => r.id === switchReq1)?.status,
          "resolved",
        );
        // Ask again on team2, then switch to null -> cancels and clears.
        yield* recordBrief(switchThread, "brief:switch-2", {
          goal: "Switch test",
          doneWhen: ["Checked"],
          plan: "1. Edit",
        });
        const switchReq2 = (yield* orchestrator.getThreadProjection(switchThread)).thread.teamBrief!
          .pendingApprovalRequestId!;
        yield* orchestrator.dispatch({
          type: "thread.metadata.update",
          commandId: CommandId.make("switch:to-null"),
          threadId: switchThread,
          agentTeamId: null,
        });
        const afterNull = yield* orchestrator.getThreadProjection(switchThread);
        assert.isNull(afterNull.thread.agentTeamId);
        assert.isUndefined(afterNull.thread.teamBrief?.pendingApprovalRequestId);
        assert.equal(
          afterNull.runtimeRequests.find((r) => r.id === switchReq2)?.status,
          "resolved",
        );
        // Switch back to team1, approve, then switch to team2 -> approval does not count.
        yield* orchestrator.dispatch({
          type: "thread.metadata.update",
          commandId: CommandId.make("switch:back-team1"),
          threadId: switchThread,
          agentTeamId: teamId,
        });
        yield* recordBrief(switchThread, "brief:switch-3", {
          goal: "Switch test",
          doneWhen: ["Checked"],
          plan: "1. Edit",
        });
        const switchReq3 = (yield* orchestrator.getThreadProjection(switchThread)).thread.teamBrief!
          .pendingApprovalRequestId!;
        yield* orchestrator
          .dispatch({
            type: "runtime-request.respond",
            commandId: CommandId.make("respond:approve-team1"),
            threadId: switchThread,
            requestId: switchReq3,
            answers: { team_plan_approval: "approve_plan" },
          })
          .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
        yield* orchestrator.dispatch({
          type: "thread.metadata.update",
          commandId: CommandId.make("switch:after-approve-team2"),
          threadId: switchThread,
          agentTeamId: team2Id,
        });
        const switchGateErr = yield* delegate({
          commandId: "del:after-team-switch",
          parentThreadId: switchThread,
          parentRunId: switchRunId,
          parentNodeId: switchNodeId,
          role: "implementation",
          task: "Should require new approval",
        }).pipe(Effect.flip);
        assert.equal(
          switchGateErr.message,
          "The current plan is not approved. Call team_brief again to ask the user.",
        );

        // 6. planApproval switched off while a question is open: recording same content cancels it.
        const toggleThread = ThreadId.make("thread:toggle-approval");
        yield* startParentWithActiveRun(toggleThread, { agentTeamId: teamToggleId });
        yield* recordBrief(toggleThread, "brief:toggle-1", {
          goal: "Toggle test",
          doneWhen: ["Checked"],
          plan: "1. Edit",
        });
        const toggleReqId = (yield* orchestrator.getThreadProjection(toggleThread)).thread
          .teamBrief!.pendingApprovalRequestId!;
        yield* settings.updateSettings({
          agentTeams: {
            [teamId]: team,
            [team2Id]: team2,
            [teamToggleId]: { ...teamToggle, planApproval: false },
            [teamNoApprovalId]: teamNoApproval,
          },
        });
        yield* recordBrief(toggleThread, "brief:toggle-same", {
          goal: "Toggle test",
          doneWhen: ["Checked"],
          plan: "1. Edit",
        });
        const afterToggle = yield* orchestrator.getThreadProjection(toggleThread);
        assert.isUndefined(afterToggle.thread.teamBrief?.pendingApprovalRequestId);
        assert.equal(
          afterToggle.runtimeRequests.find((r) => r.id === toggleReqId)?.status,
          "cancelled",
        );
      }),
  );

  it.effect("opens no approval question and gates no writers when planApproval is off", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const threadId = ThreadId.make("thread:plan-approval-off");
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
        agentTeamId: teamNoApprovalId,
      });
      yield* recordBrief(threadId, "brief:off-1", {
        goal: "Ship fast",
        doneWhen: ["Works"],
        plan: "Just do it",
      });
      const proj = yield* orchestrator.getThreadProjection(threadId);
      assert.isUndefined(proj.thread.teamBrief?.pendingApprovalRequestId);
      assert.equal(proj.runtimeRequests.length, 0);
      yield* delegate({
        commandId: "del:off-impl",
        parentThreadId: threadId,
        parentRunId: runId,
        parentNodeId: nodeId,
        role: "implementation",
        task: "Build it",
      });
      assert.equal((yield* orchestrator.getThreadProjection(threadId)).subagents.length, 1);
    }),
  );

  const startReview = (key: string, doneWhen: ReadonlyArray<string> = ["Tests pass", "Docs"]) =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const threadId = ThreadId.make(`thread:review-${key}`);
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId, {
        agentTeamId: teamNoApprovalId,
      });
      yield* recordBrief(threadId, `brief:review-${key}`, { doneWhen });
      yield* delegate({
        commandId: `del:review-${key}`,
        parentThreadId: threadId,
        parentRunId: runId,
        parentNodeId: nodeId,
        role: "review",
        access: "read-only",
        task: "Check the work",
      });
      const task = (yield* orchestrator.getThreadProjection(threadId)).subagents[0]!;
      const childThreadId = task.childThreadId!;
      const childRun = (yield* orchestrator.getThreadProjection(childThreadId)).runs[0]!;
      return { threadId, runId, task, childThreadId, childRun };
    });

  it.effect.each([
    { key: "pass", statuses: ["pass", "pass"], outcome: "pass" },
    { key: "fail", statuses: ["pass", "fail"], outcome: "fail" },
    { key: "unverified", statuses: ["not_verified", "pass"], outcome: "not_verified" },
    { key: "missing", statuses: [], outcome: "missing" },
  ])("stores a $outcome verdict and tells the lead before the reviewer's text", (scenario) =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const eventSink = yield* EventSink.EventSinkV2;
      const { threadId, runId, task, childThreadId, childRun } = yield* startReview(scenario.key);
      assert.isDefined(childRun.outputSchema);
      assert.equal(task.access, "read-only");
      if (scenario.statuses.length > 0) {
        yield* submit(childThreadId, childRun.id, ...scenario.statuses);
      }
      const now = yield* DateTime.now;
      const reviewerText = "long ".repeat(10_000);
      yield* eventSink.write({
        events: [
          {
            id: EventId.make(`text:${scenario.key}`),
            type: "message.updated",
            threadId: childThreadId,
            runId: childRun.id,
            providerInstanceId: instanceId,
            occurredAt: now,
            payload: {
              id: MessageId.make(`assistant:${scenario.key}`),
              threadId: childThreadId,
              runId: childRun.id,
              nodeId: childRun.rootNodeId,
              role: "assistant",
              text: reviewerText,
              attachments: [],
              streaming: false,
              createdBy: "agent",
              creationSource: "provider",
              createdAt: now,
              updatedAt: now,
            },
          },
        ],
      });

      const settled = yield* settle(threadId, childThreadId, childRun.id);
      assert.equal(settled.reviewVerdict?.outcome, scenario.outcome);
      assert.equal(settled.reviewVerdict?.briefRevisionId, task.briefRevisionId);
      yield* orchestrator.recoverDelegatedTasks;
      const projection = yield* orchestrator.getThreadProjection(threadId);
      assert.deepEqual(projection.subagents[0]?.reviewVerdict, settled.reviewVerdict);

      const wake = yield* wakeLead(threadId, runId);
      assert.include(wake.text, `Review verdict: ${scenario.outcome.toUpperCase()}`);
      assert.include(wake.text, `task_status with taskId ${task.id}`);
      assert.notInclude(wake.text, "long long");

      // A follow-up to the finished reviewer is its own task, and not a review to judge.
      yield* orchestrator.dispatch({
        type: "message.dispatch",
        commandId: CommandId.make(`followup:${scenario.key}`),
        threadId: childThreadId,
        senderThreadId: threadId,
        messageId: MessageId.make(`followup:${scenario.key}`),
        text: "Why?",
        attachments: [],
        modelSelection,
        dispatchMode: { type: "start_immediately" },
        createdBy: "agent",
        creationSource: "mcp",
      });
      const followUp = (yield* orchestrator.getThreadProjection(threadId)).subagents.find(
        (row) => row.id !== task.id,
      )!;
      assert.equal(followUp.childThreadId, childThreadId);
      assert.equal(followUp.access, "read-only");
      assert.isUndefined(followUp.briefRevisionId);
      assert.isUndefined(followUp.reviewVerdict);
    }),
  );

  it.effect("gives a cancelled or failed review no verdict", () =>
    Effect.gen(function* () {
      for (const status of ["cancelled", "failed"] as const) {
        const { threadId, runId, childThreadId, childRun } = yield* startReview(status);
        yield* submit(childThreadId, childRun.id, "pass", "pass");
        const settled = yield* settle(threadId, childThreadId, childRun.id, status);
        assert.equal(settled.status, status);
        assert.isUndefined(settled.reviewVerdict);
        if (status === "failed") {
          assert.include((yield* wakeLead(threadId, runId)).text, "No review verdict");
        }
      }
    }),
  );

  it.effect("takes a corrected verdict from a reviewer whose turn has ended", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { childThreadId, childRun } = yield* startReview("corrected");
      yield* submit(childThreadId, childRun.id, "pass", "pass");
      yield* finishRun(childThreadId, childRun.id, "completed");
      const value = {
        checks: Object.fromEntries(
          ["1", "2"].map((key) => [key, { status: "fail", reason: "Looked again." }]),
        ),
        findings: [],
      };
      yield* orchestrator.dispatch({
        type: "run.output.submit",
        commandId: CommandId.make("submit:corrected"),
        threadId: childThreadId,
        runId: childRun.id,
        value,
      });
      const [run] = (yield* orchestrator.getThreadProjection(childThreadId)).runs;
      assert.deepEqual(run?.output?.value, value);
    }),
  );

  it.effect("judges the checks the reviewer was given, across a restarted turn", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const { threadId, task, childThreadId, childRun } = yield* startReview("edited", [
        "Old check",
      ]);
      yield* recordBrief(threadId, "brief:review-edited-2", { doneWhen: ["New", "Checks"] });
      yield* attachNativeTurn(
        childThreadId,
        ProviderThreadId.make("pt:review-edited"),
        ProviderSessionId.make("ps:review-edited"),
        childRun.id,
        "review-edited",
        1,
        "running",
      );
      yield* submit(childThreadId, childRun.id, "pass");
      const recovery = yield* ProviderRuntimeRecoveryService.ProviderRuntimeRecoveryService;
      yield* recovery.reconcile("startup");
      yield* orchestrator.dispatch({
        type: "message.dispatch",
        commandId: CommandId.make("continue:review-edited"),
        threadId: childThreadId,
        messageId: MessageId.make("continue:review-edited"),
        text: "Continue.",
        attachments: [],
        modelSelection,
        dispatchMode: { type: "queue_after_active" },
        restartContinuationOfRunId: childRun.id,
        createdBy: "system",
        creationSource: "server",
      });
      const continuation = (yield* orchestrator.getThreadProjection(childThreadId)).runs.find(
        (run) => run.id !== childRun.id,
      )!;
      assert.deepEqual(continuation.outputSchema, childRun.outputSchema);
      const settled = yield* settle(threadId, childThreadId, continuation.id);
      assert.equal(settled.reviewVerdict?.outcome, "pass");
      assert.deepEqual(
        settled.reviewVerdict?.checks.map((check) => check.check),
        ["Old check"],
      );
      assert.equal(settled.reviewVerdict?.briefRevisionId, task.briefRevisionId);
    }),
  );

  it.effect("asks no verdict of other roles, or of a review without a team", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const settings = yield* ServerSettings.ServerSettingsService;
      const cases = [
        { key: "other-role", agentTeamId: teamNoApprovalId, role: "research" as const },
        { key: "no-team", agentTeamId: undefined, role: "review" as const },
        { key: "deleted-team", agentTeamId: teamNoApprovalId, role: "review" as const },
      ];
      for (const { key, agentTeamId, role } of cases) {
        const threadId = ThreadId.make(`thread:schema-${key}`);
        const { runId, nodeId } = yield* startParentWithActiveRun(
          threadId,
          agentTeamId === undefined ? {} : { agentTeamId },
        );
        if (agentTeamId !== undefined) yield* recordBrief(threadId, `brief:schema-${key}`);
        if (key === "deleted-team") {
          yield* settings.updateSettings({ agentTeams: { [teamNoApprovalId]: null } });
        }
        yield* delegate({
          commandId: `del:schema-${key}`,
          parentThreadId: threadId,
          parentRunId: runId,
          parentNodeId: nodeId,
          role,
          task: "Look",
        });
        yield* settings.updateSettings({ agentTeams: { [teamNoApprovalId]: teamNoApproval } });
        const task = (yield* orchestrator.getThreadProjection(threadId)).subagents[0]!;
        const child = yield* orchestrator.getThreadProjection(task.childThreadId!);
        assert.isUndefined(child.runs[0]?.outputSchema, key);
        assert.equal(task.access, "write", key);
      }
    }),
  );
});

const limitId = AgentTeamId.make("team-limit");
const fixedId = AgentTeamId.make("team-fixed");
const strictId = AgentTeamId.make("team-strict");
const limitTeam: AgentTeam = { ...team, planApproval: false, maxParallel: 4, maxReviewRounds: 1 };
const flowTeams = {
  [limitId]: limitTeam,
  [fixedId]: { ...team, planApproval: false, maxParallel: 4, flow: "fixed" },
  [strictId]: { ...team, maxReviewRounds: 0 },
} satisfies Record<string, AgentTeam>;

type Role = NonNullable<Parameters<typeof delegate>[0]["role"]>;

/** Timestamps order a team's work, and the test clock stands still unless told. */
const tick = TestClock.adjust("1 second");

const startTeam = (key: string, agentTeamId: AgentTeamId) =>
  Effect.gen(function* () {
    const threadId = ThreadId.make(`thread:flow-${key}`);
    const run = yield* startParentWithActiveRun(threadId, { agentTeamId });
    yield* recordBrief(threadId, `brief:flow-${key}`);
    yield* tick;
    return { threadId, ...run };
  });

type Lead = Effect.Success<ReturnType<typeof startTeam>>;

const request = (lead: Lead, key: string, role: Role) =>
  delegate({
    commandId: `del:${lead.threadId}:${key}`,
    parentThreadId: lead.threadId,
    parentRunId: lead.runId,
    parentNodeId: lead.nodeId,
    role,
    ...(role === "implementation" || role === "general" ? {} : { access: "read-only" as const }),
    task: `Task ${key}`,
  });

const threadOf = (threadId: ThreadId) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    return yield* orchestrator.getThreadProjection(threadId);
  });

const start = (lead: Lead, key: string, role: Role) =>
  Effect.gen(function* () {
    yield* request(lead, key, role);
    yield* tick;
    return (yield* threadOf(lead.threadId)).subagents.find((row) => row.prompt.endsWith(key))!;
  });

/** Ends a child's run and lets the server settle the task. */
const end = (
  lead: Lead,
  taskId: NodeId,
  status: "completed" | "cancelled" | "failed" = "completed",
  ...verdict: ReadonlyArray<string>
) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const task = (yield* threadOf(lead.threadId)).subagents.find((row) => row.id === taskId)!;
    const childRun = (yield* threadOf(task.childThreadId!)).runs.at(-1)!;
    if (verdict.length > 0) yield* submit(task.childThreadId!, childRun.id, ...verdict);
    yield* finishRun(task.childThreadId!, childRun.id, status);
    yield* orchestrator.recoverDelegatedTasks;
    yield* tick;
  });

const work = (lead: Lead, key: string, role: Role, ...verdict: ReadonlyArray<string>) =>
  Effect.gen(function* () {
    const task = yield* start(lead, key, role);
    yield* end(lead, task.id, "completed", ...verdict);
    return task;
  });

const send = (
  threadId: ThreadId,
  key: string,
  from: { readonly lead?: ThreadId; readonly notification?: true } = {},
) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    const byAgent = from.lead !== undefined || from.notification === true;
    return yield* orchestrator.dispatch({
      type: "message.dispatch",
      commandId: CommandId.make(`send:${threadId}:${key}`),
      threadId,
      messageId: MessageId.make(`send:${threadId}:${key}`),
      text: key,
      attachments: [],
      modelSelection,
      dispatchMode: { type: from.notification ? "queue_after_active" : "start_immediately" },
      createdBy: byAgent ? "agent" : "user",
      creationSource: from.notification ? "server" : byAgent ? "mcp" : "web",
      ...(from.lead === undefined ? {} : { senderThreadId: from.lead }),
      ...(from.notification === undefined
        ? {}
        : {
            notification: {
              source: { kind: "system" as const },
              outcome: "updated" as const,
              summary: "Something happened",
            },
          }),
    });
  });

/** Ends the lead's turn, then has `from` start its next one. */
const nextTurn = (lead: Lead, key: string, from: Parameters<typeof send>[2] = {}) =>
  Effect.gen(function* () {
    yield* finishRun(lead.threadId, lead.runId, "completed");
    yield* tick;
    yield* send(lead.threadId, key, from);
    yield* tick;
    const run = (yield* threadOf(lead.threadId)).runs.at(-1)!;
    return { threadId: lead.threadId, runId: run.id, nodeId: run.rootNodeId! };
  });

const skip = (threadId: ThreadId, key: string, step: string, skipped = true, asUser = true) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    return yield* orchestrator
      .dispatch({
        type: "team_step.set_skipped",
        commandId: CommandId.make(`skip:${threadId}:${key}`),
        threadId,
        step,
        skipped,
      })
      .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, asUser));
  });

const refusedWith = <A, E extends { readonly message: string; readonly _tag: string }, R>(
  effect: Effect.Effect<A, E, R>,
  text: string,
) =>
  effect.pipe(
    Effect.flip,
    Effect.map((error) => {
      assert.equal(error._tag, "OrchestratorTeamDelegationRefusedError");
      assert.include(error.message, text);
    }),
  );

const remoteTask = (lead: Lead, key: string, role: Role) =>
  Effect.gen(function* () {
    const orchestrator = yield* Orchestrator.OrchestratorV2;
    return yield* orchestrator.dispatch({
      type: "delegated_task.remote.request",
      commandId: CommandId.make(`remote:${lead.threadId}:${key}`),
      parentThreadId: lead.threadId,
      parentRunId: lead.runId,
      parentNodeId: lead.nodeId,
      task: `Task ${key}`,
      role,
      driver: ProviderDriverKind.make("remote"),
      modelSelection,
      remoteChild: {
        environmentId: EnvironmentId.make("env:other"),
        threadId: ThreadId.make(`thread:remote-${key}`),
        label: "Other",
      },
    });
  });

it.layer(makeLayer(flowTeams))("TeamFlow", (it) => {
  it.effect("limits fixes after a failed review until the user writes", () =>
    Effect.gen(function* () {
      const receipts = yield* CommandReceiptStore.CommandReceiptStoreV2;
      const recovery = yield* ProviderRuntimeRecoveryService.ProviderRuntimeRecoveryService;
      let lead = yield* startTeam("limit", limitId);
      yield* work(lead, "review", "review", "fail");
      yield* work(lead, "fix-1", "implementation");
      const limit = "allows at most 1 further task";
      yield* refusedWith(request(lead, "fix-2", "implementation"), limit);
      yield* refusedWith(request(lead, "general", "general"), limit);
      assert.isTrue(
        Option.isNone(yield* receipts.getByCommandId(CommandId.make(`del:${lead.threadId}:fix-2`))),
      );
      // Readers go on, and a review without a verdict settles nothing.
      yield* work(lead, "advice", "advisor");
      yield* work(lead, "review-missing", "review");
      yield* recordBrief(lead.threadId, "brief:flow-limit-2", { goal: "Another goal" });
      yield* refusedWith(request(lead, "fix-2", "implementation"), limit);

      // Nothing but stored rows: a restart changes nothing.
      yield* finishRun(lead.threadId, lead.runId, "completed");
      yield* recovery.reconcile("startup");
      yield* tick;
      for (const [key, from] of [
        ["notification", { notification: true }],
        ["other-thread", { lead: ThreadId.make("thread:someone-else") }],
        ["/compact", {}],
      ] as const) {
        lead = yield* nextTurn(lead, key, from);
        yield* refusedWith(request(lead, "fix-2", "implementation"), limit);
      }

      lead = yield* nextTurn(lead, "Go on");
      yield* request(lead, "fix-2", "implementation");
      assert.isTrue((yield* request(lead, "fix-2", "implementation")).replayed);
    }),
  );

  it.effect("does not start over on a wake or a scheduled task", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const lead = yield* startTeam("wake", limitId);
      yield* work(lead, "review", "review", "fail");
      yield* wakeLead(lead.threadId, lead.runId);
      yield* orchestrator.dispatch({
        type: "message.dispatch",
        commandId: CommandId.make("scheduled:flow-wake"),
        threadId: lead.threadId,
        messageId: MessageId.make("scheduled:flow-wake"),
        scheduledTaskId: ScheduledTaskId.make("task:nightly"),
        text: "Nightly run",
        attachments: [],
        dispatchMode: { type: "queue_after_active" },
        createdBy: "user",
        creationSource: "server",
      });
      yield* finishRun(lead.threadId, lead.runId, "completed");
      yield* tick;
      // Ends the turns they queued.
      for (const row of (yield* threadOf(lead.threadId)).runs) {
        if (row.id !== lead.runId) yield* finishRun(lead.threadId, row.id, "completed");
      }
      yield* tick;
      yield* send(lead.threadId, "/compact");
      const latest = (yield* threadOf(lead.threadId)).runs.at(-1)!;
      const next = { threadId: lead.threadId, runId: latest.id, nodeId: latest.rootNodeId! };
      yield* work(next, "fix-1", "implementation");
      yield* refusedWith(request(next, "fix-2", "implementation"), "at most 1");
    }),
  );

  it.effect("starts over on a passed review and on a raised limit", () =>
    Effect.gen(function* () {
      const settings = yield* ServerSettings.ServerSettingsService;
      const lead = yield* startTeam("pass", limitId);
      yield* work(lead, "review", "review", "not_verified");
      yield* work(lead, "fix-1", "implementation");
      yield* refusedWith(request(lead, "fix-2", "implementation"), "at most 1");
      yield* settings.updateSettings({
        agentTeams: { [limitId]: { ...limitTeam, maxReviewRounds: 2 } },
      });
      yield* work(lead, "fix-2", "implementation");
      yield* refusedWith(request(lead, "fix-3", "implementation"), "at most 2");
      yield* settings.updateSettings({ agentTeams: { [limitId]: limitTeam } });
      yield* work(lead, "review-2", "review", "pass");
      yield* request(lead, "fix-3", "implementation");
    }),
  );

  it.effect("starts over on the user's decision on the plan", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const store = yield* ProjectionStore.ProjectionStoreV2;
      const lead = yield* startTeam("decision", strictId);
      const answer = (key: string) =>
        Effect.gen(function* () {
          const { revisionId } = (yield* threadOf(lead.threadId)).thread.teamBrief!;
          yield* orchestrator
            .dispatch({
              type: "team_brief.answer",
              commandId: CommandId.make(`answer:${key}`),
              threadId: lead.threadId,
              revisionId,
              decision: "approve",
            })
            .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, true));
          yield* tick;
        });
      yield* recordBrief(lead.threadId, "brief:decision-plan", { plan: "1. Build" });
      yield* answer("first");
      yield* work(lead, "review", "review", "fail");
      yield* refusedWith(request(lead, "fix", "implementation"), "allows no further tasks");
      yield* recordBrief(lead.threadId, "brief:decision-plan-2", { plan: "1. Fix" });
      yield* answer("second");
      yield* request(lead, "fix", "implementation");
      const { messages } = yield* store.getTeamHistory(lead.threadId);
      assert.equal(messages.filter((message) => message.decision).length, 2);
    }),
  );

  it.effect.each([
    { key: "agent", asUser: false, live: false, counted: 0 },
    { key: "user", asUser: true, live: false, counted: 1 },
    { key: "agent-live", asUser: false, live: true, counted: 0 },
    { key: "user-live", asUser: true, live: true, counted: 1 },
  ])("counts a question answered by the $key as the user stepping in: $asUser", (scenario) =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const eventSink = yield* EventSink.EventSinkV2;
      const store = yield* ProjectionStore.ProjectionStoreV2;
      const lead = yield* startTeam(`question-${scenario.key}`, strictId);
      yield* recordBrief(lead.threadId, `brief:question-${scenario.key}`, { plan: "1. Build" });
      // Turns the plan's question into an ordinary one an agent may answer.
      const projection = yield* threadOf(lead.threadId);
      const pending = projection.runtimeRequests[0]!;
      const item = projection.turnItems.find((entry) => entry.type === "user_input_request")!;
      assert.equal(item.type, "user_input_request");
      if (item.type !== "user_input_request") return;
      const { userOnly: _userOnly, ...openRequest } = pending;
      if (scenario.live) {
        yield* eventSink.write({
          events: [
            {
              id: EventId.make(`session:${scenario.key}`),
              type: "provider-session.attached",
              threadId: lead.threadId,
              occurredAt: yield* DateTime.now,
              payload: {
                id: ProviderSessionId.make(`ps:${scenario.key}`),
                driver: ProviderDriverKind.make("codex"),
                providerInstanceId: modelSelection.instanceId,
                status: "running",
                cwd: process.cwd(),
                model: modelSelection.model,
                capabilities: CodexProviderCapabilitiesV2,
                createdAt: yield* DateTime.now,
                updatedAt: yield* DateTime.now,
                lastError: null,
              },
            },
          ],
        });
      }
      const now = yield* DateTime.now;
      yield* eventSink.write({
        events: [
          {
            id: EventId.make(`open:${scenario.key}`),
            type: "runtime-request.updated",
            threadId: lead.threadId,
            nodeId: pending.nodeId,
            occurredAt: now,
            payload: {
              ...openRequest,
              ...(scenario.live
                ? {
                    responseCapability: {
                      type: "live",
                      providerSessionId: ProviderSessionId.make(`ps:${scenario.key}`),
                    },
                  }
                : {}),
            },
          },
          {
            id: EventId.make(`ordinary:${scenario.key}`),
            type: "turn-item.updated",
            threadId: lead.threadId,
            occurredAt: now,
            payload: { ...item, questions: [{ ...item.questions[0]!, id: "ordinary" }] },
          },
        ],
      });
      const before = (yield* store.getTeamHistory(lead.threadId)).messages.length;
      yield* orchestrator
        .dispatch({
          type: "runtime-request.respond",
          commandId: CommandId.make(`answer-question:${scenario.key}`),
          threadId: lead.threadId,
          requestId: pending.id,
          answers: { ordinary: "Go on" },
        })
        .pipe(Effect.provideService(UserOnlyRequestAnswerAllowed, scenario.asUser));
      assert.equal(
        (yield* store.getTeamHistory(lead.threadId)).messages.length - before,
        scenario.counted,
      );
    }),
  );

  it.effect("counts the lead's follow-up to a writer, and never refuses the user's", () =>
    Effect.gen(function* () {
      const receipts = yield* CommandReceiptStore.CommandReceiptStoreV2;
      const lead = yield* startTeam("followup", limitId);
      const built = yield* work(lead, "build", "implementation");
      const child = built.childThreadId!;
      yield* work(lead, "review", "review", "fail");

      yield* send(child, "fix-it", { lead: lead.threadId });
      yield* tick;
      // The follow-up is a running writer: no review yet.
      yield* refusedWith(request(lead, "review-2", "review"), "A review waits until");
      const followUp = (yield* threadOf(lead.threadId)).subagents.at(-1)!;
      yield* end(lead, followUp.id);
      yield* refusedWith(request(lead, "fix-2", "implementation"), "at most 1");
      yield* refusedWith(send(child, "again", { lead: lead.threadId }), "at most 1");
      assert.isTrue(
        Option.isNone(yield* receipts.getByCommandId(CommandId.make(`send:${child}:again`))),
      );
      const count = (yield* threadOf(lead.threadId)).subagents.length;
      yield* send(child, "from the user");
      assert.equal((yield* threadOf(lead.threadId)).subagents.length, count + 1);
    }),
  );

  it.effect("holds a review for running writers, not for readers or other machines", () =>
    Effect.gen(function* () {
      const lead = yield* startTeam("review-waits", limitId);
      yield* start(lead, "read", "research");
      yield* remoteTask(lead, "remote", "implementation");
      yield* request(lead, "review-1", "review");
      const writer = yield* start(lead, "write", "implementation");
      yield* refusedWith(request(lead, "review-2", "review"), "Task write");
      yield* end(lead, writer.id, "cancelled");
      yield* request(lead, "review-2", "review");
    }),
  );

  it.effect("holds a task on another machine to the order and the limit", () =>
    Effect.gen(function* () {
      const fixed = yield* startTeam("remote-order", fixedId);
      yield* refusedWith(remoteTask(fixed, "early", "implementation"), "waits for: research, plan");
      const lead = yield* startTeam("remote-limit", limitId);
      yield* work(lead, "review", "review", "fail");
      yield* remoteTask(lead, "fix-1", "implementation");
      yield* refusedWith(remoteTask(lead, "fix-2", "review"), "at most 1");
      yield* refusedWith(request(lead, "fix-3", "implementation"), "at most 1");
    }),
  );

  it.effect("follows a Fixed team's steps, also past a deleted child", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const lead = yield* startTeam("fixed", fixedId);
      yield* refusedWith(request(lead, "build", "implementation"), "waits for: research, plan");
      yield* work(lead, "advice", "advisor");
      const failed = yield* start(lead, "research-failed", "research");
      yield* end(lead, failed.id, "failed");
      yield* refusedWith(request(lead, "plan", "plan"), "waits for: research");
      const research = yield* work(lead, "research", "research");
      yield* orchestrator.dispatch({
        type: "thread.delete",
        commandId: CommandId.make("delete:flow-research"),
        threadId: research.childThreadId!,
      });
      yield* work(lead, "plan", "plan");
      yield* refusedWith(request(lead, "review", "review"), "waits for: implementation");
      yield* work(lead, "build", "implementation");
      yield* work(lead, "review", "review", "fail");
      // A fix goes straight to implementation and review.
      const fix = yield* work(lead, "fix", "implementation");
      yield* work(lead, "review-2", "review", "pass");

      const next = yield* nextTurn(lead, "Now something else");
      yield* refusedWith(request(next, "more", "implementation"), "waits for: research, plan");
      // Nor may the lead go around the order through a finished writer. The user may.
      const child = fix.childThreadId!;
      yield* refusedWith(send(child, "more", { lead: lead.threadId }), "waits for: research, plan");
      yield* send(child, "from the user");
    }),
  );

  it.effect("keeps a skip made between two requests for the second", () =>
    Effect.gen(function* () {
      const lead = yield* startTeam("skip-ahead", fixedId);
      yield* skip(lead.threadId, "first", "research");
      yield* tick;
      yield* work(lead, "plan", "plan");
      yield* work(lead, "build", "implementation");
      yield* work(lead, "review", "review", "pass");
      assert.equal((yield* skip(lead.threadId, "again", "research")).storedEvents.length, 1);
      yield* tick;
      assert.equal((yield* skip(lead.threadId, "undo", "research", false)).storedEvents.length, 1);
      yield* tick;
      yield* skip(lead.threadId, "after all", "research");
      yield* tick;
      const next = yield* nextTurn(lead, "Now something else");
      yield* refusedWith(request(next, "research", "research"), "The user skipped the");
      yield* refusedWith(request(next, "build-2", "implementation"), "waits for: plan.");
      yield* work(next, "plan-2", "plan");
      yield* request(next, "build-2", "implementation");
    }),
  );

  it.effect("skips a step for the user only, and undoes it", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const lead = yield* startTeam("skip", fixedId);
      yield* refusedWith(skip(lead.threadId, "agent", "research", true, false), "Only the user");
      yield* refusedWith(skip(lead.threadId, "unknown", "advisor"), 'no "advisor" step');
      assert.equal((yield* skip(lead.threadId, "first", "research")).storedEvents.length, 1);
      assert.equal((yield* skip(lead.threadId, "twice", "research")).storedEvents.length, 0);
      assert.equal((yield* skip(lead.threadId, "none", "plan", false)).storedEvents.length, 0);
      yield* tick;
      yield* skip(lead.threadId, "plan", "plan");
      assert.equal((yield* threadOf(lead.threadId)).thread.teamSkips?.length, 2);
      yield* tick;
      const build = yield* start(lead, "build", "implementation");
      yield* end(lead, build.id, "cancelled");
      // Children, forks and side chats take no skips with them.
      assert.isUndefined((yield* threadOf(build.childThreadId!)).thread.teamSkips);

      yield* skip(lead.threadId, "undo", "plan", false);
      yield* refusedWith(request(lead, "build-2", "implementation"), "waits for: plan");

      // Another team voids them, and undoing still works there.
      const setTeam = (key: string, agentTeamId: AgentTeamId | null) =>
        orchestrator.dispatch({
          type: "thread.metadata.update",
          commandId: CommandId.make(`team:${key}`),
          threadId: lead.threadId,
          agentTeamId,
        });
      yield* setTeam("auto", limitId);
      yield* refusedWith(skip(lead.threadId, "auto", "plan"), "runs in Auto");
      yield* setTeam("none", null);
      yield* refusedWith(skip(lead.threadId, "no-team", "plan"), "does not lead an agent team");
      yield* skip(lead.threadId, "undo-anywhere", "research", false);
      assert.deepEqual((yield* threadOf(lead.threadId)).thread.teamSkips, []);

      yield* orchestrator.dispatch({
        type: "thread.archive",
        commandId: CommandId.make("archive:flow-skip"),
        threadId: lead.threadId,
      });
      const archived = yield* skip(lead.threadId, "archived", "plan").pipe(Effect.flip);
      assert.include(String((archived as { cause?: unknown }).cause), "is archived.");
    }),
  );

  it.effect("keeps a fork free of skips and voids them when their run is rewound", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const lead = yield* startTeam("rewind", fixedId);
      yield* finishRun(lead.threadId, lead.runId, "completed");
      yield* tick;
      yield* send(lead.threadId, "second");
      const second = (yield* threadOf(lead.threadId)).runs.at(-1)!;
      yield* skip(lead.threadId, "research", "research");
      const next = { threadId: lead.threadId, runId: second.id, nodeId: second.rootNodeId! };
      yield* work(next, "plan", "plan");
      yield* request(next, "build", "implementation");

      for (const sideChat of [false, true]) {
        const targetThreadId = ThreadId.make(`thread:flow-fork-${sideChat}`);
        yield* orchestrator.dispatch({
          type: "thread.fork",
          commandId: CommandId.make(`fork:${sideChat}`),
          sourceThreadId: lead.threadId,
          targetThreadId,
          sourcePoint: { type: "run", runId: lead.runId },
          sideChat,
          createdBy: "user",
          creationSource: "web",
        });
        assert.isUndefined((yield* threadOf(targetThreadId)).thread.teamSkips);
      }

      yield* finishRun(lead.threadId, second.id, "rolled_back");
      yield* tick;
      yield* send(lead.threadId, "third");
      const third = (yield* threadOf(lead.threadId)).runs.at(-1)!;
      const after = { threadId: lead.threadId, runId: third.id, nodeId: third.rootNodeId! };
      // Both the skip and the completed plan went with the run.
      yield* refusedWith(request(after, "plan-2", "plan"), "waits for: research");
      yield* skip(lead.threadId, "again", "research");
      yield* request(after, "plan-2", "plan");
    }),
  );

  const progressOf = (threadId: ThreadId) =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      return yield* orchestrator.getTeamProgress(threadId);
    });
  /** `state`, followed by `+skip` or `+undo` for what is offered. */
  const stepsOf = (threadId: ThreadId) =>
    Effect.map(progressOf(threadId), ({ steps }) =>
      steps.map((row) => `${row.state}${row.canSkip ? "+skip" : ""}${row.canUndo ? "+undo" : ""}`),
    );

  it.effect("reports a Fixed team's steps through its work, a skip and an undo", () =>
    Effect.gen(function* () {
      const lead = yield* startTeam("progress", fixedId);
      assert.deepEqual(yield* stepsOf(lead.threadId), [
        "todo+skip",
        "todo+skip",
        "todo+skip",
        "todo+skip",
      ]);
      const research = yield* start(lead, "research", "research");
      assert.equal((yield* stepsOf(lead.threadId))[0], "running+skip");
      yield* end(lead, research.id);
      yield* skip(lead.threadId, "plan", "plan");
      yield* tick;
      assert.deepEqual(yield* stepsOf(lead.threadId), [
        "done",
        "skipped+undo",
        "todo+skip",
        "todo+skip",
      ]);
      yield* skip(lead.threadId, "undo", "plan", false);
      assert.equal((yield* stepsOf(lead.threadId))[1], "todo+skip");
      yield* work(lead, "plan", "plan");
      yield* work(lead, "build", "implementation");
      yield* skip(lead.threadId, "review", "review");
      yield* tick;
      // The piece is over: the last skip can still be taken back.
      assert.deepEqual(yield* stepsOf(lead.threadId), ["done", "done", "done", "skipped+undo"]);
      yield* skip(lead.threadId, "undo-review", "review", false);
      assert.deepEqual(yield* stepsOf(lead.threadId), ["done", "done", "done", "todo+skip"]);

      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const review = yield* start(lead, "review", "review");
      assert.equal((yield* stepsOf(lead.threadId))[3], "running+skip");
      yield* orchestrator.dispatch({
        type: "thread.delete",
        commandId: CommandId.make("delete:flow-progress-review"),
        threadId: review.childThreadId!,
      });
      assert.equal((yield* stepsOf(lead.threadId))[3], "todo+skip");
      const archived = yield* startTeam("progress-archived", fixedId);
      yield* finishRun(archived.threadId, archived.runId, "completed");
      yield* orchestrator.dispatch({
        type: "thread.archive",
        commandId: CommandId.make("archive:flow-progress"),
        threadId: archived.threadId,
      });
      assert.equal((yield* stepsOf(archived.threadId))[3], "todo");
    }),
  );

  it.effect("reports the fix rounds as delegating enforces them", () =>
    Effect.gen(function* () {
      let lead = yield* startTeam("progress-rounds", limitId);
      assert.deepEqual(yield* progressOf(lead.threadId), { steps: [], rounds: null });
      yield* work(lead, "review", "review", "fail");
      assert.deepEqual((yield* progressOf(lead.threadId)).rounds, {
        used: 0,
        limit: 1,
        waiting: false,
      });
      yield* work(lead, "fix-1", "implementation");
      assert.deepEqual((yield* progressOf(lead.threadId)).rounds, {
        used: 1,
        limit: 1,
        waiting: true,
      });
      yield* refusedWith(request(lead, "fix-2", "implementation"), "at most 1");
      lead = yield* nextTurn(lead, "Go on");
      assert.isNull((yield* progressOf(lead.threadId)).rounds);
      yield* request(lead, "fix-2", "implementation");
    }),
  );

  it.effect("reports nothing without a team, and refuses a thread that is gone", () =>
    Effect.gen(function* () {
      const orchestrator = yield* Orchestrator.OrchestratorV2;
      const settings = yield* ServerSettings.ServerSettingsService;
      const nothing = { steps: [], rounds: null };
      const plain = ThreadId.make("thread:flow-progress-plain");
      yield* startParentWithActiveRun(plain);
      assert.deepEqual(yield* progressOf(plain), nothing);

      const goneId = AgentTeamId.make("team-gone");
      const gone: AgentTeam = { ...limitTeam, flow: "fixed" };
      yield* settings.updateSettings({ agentTeams: { [goneId]: gone } });
      const lead = yield* startTeam("progress-gone", goneId);
      assert.equal((yield* progressOf(lead.threadId)).steps.length, 4);
      yield* settings.updateSettings({ agentTeams: { [goneId]: null } });
      assert.deepEqual(yield* progressOf(lead.threadId), nothing);

      yield* orchestrator.dispatch({
        type: "thread.delete",
        commandId: CommandId.make("delete:flow-progress"),
        threadId: plain,
      });
      for (const threadId of [plain, ThreadId.make("thread:flow-progress-unknown")]) {
        const error = yield* progressOf(threadId).pipe(Effect.flip);
        assert.equal(error._tag, "OrchestratorProjectionError");
      }
    }),
  );
});
