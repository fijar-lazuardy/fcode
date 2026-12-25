import { assert, it } from "@effect/vitest";
import {
  type AgentTeam,
  AgentTeamId,
  CommandId,
  EventId,
  MessageId,
  NodeId,
  ProjectId,
  ProviderDriverKind,
  ProviderInstanceId,
  type RunId,
  RuntimeRequestId,
  ThreadId,
} from "@t3tools/contracts";
import type * as ProviderAdapter from "@t3tools/provider-core/server/ProviderAdapter";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";

import * as ServerSettings from "../serverSettings.ts";
import * as SqlitePersistence from "../persistence/Sqlite.ts";
import { CodexProviderCapabilitiesV2 } from "./Adapters/CodexAdapterV2.ts";
import * as CommandReceiptStore from "./CommandReceiptStore.ts";
import * as EventSink from "./EventSink.ts";
import * as Orchestrator from "./Orchestrator.ts";
import * as ProjectionStore from "./ProjectionStore.ts";
import * as ProviderAdapterRegistry from "./ProviderAdapterRegistry.ts";
import * as ProviderReplayHarness from "./testkit/ProviderReplayHarness.ts";

const instanceId = ProviderInstanceId.make("codex");
const modelSelection = { instanceId, model: "gpt-5" };
const teamId = AgentTeamId.make("team-1");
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
  return Layer.mergeAll(
    layerDatabase,
    layerSettings,
    CommandReceiptStore.layer.pipe(Layer.provide(layerDatabase)),
    ProjectionStore.layer.pipe(Layer.provide(layerDatabase)),
    ProviderReplayHarness.layerWithRegistry(
      { name: "team-brief-gate" },
      ProviderAdapterRegistry.layerFromAdapters([adapter]),
      { databaseLayer: layerDatabase, runEffectWorker: false, serverSettingsLayer: layerSettings },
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
  recordedInRunId: RunId | null,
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
      recordedInRunId,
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

it.layer(makeLayer({ [teamId]: team }))("TeamBriefGate", (it) => {
  it.effect("refuses team_brief.set without a team and records no rejected receipt", () =>
    Effect.gen(function* () {
      const receipts = yield* CommandReceiptStore.CommandReceiptStoreV2;
      const threadId = ThreadId.make("thread:no-team");
      const { runId } = yield* startParentWithActiveRun(threadId);
      const commandId = CommandId.make("brief:no-team");
      const error = yield* recordBrief(threadId, commandId, runId).pipe(Effect.flip);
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
        const { runId } = yield* startParentWithActiveRun(threadId, { agentTeamId: teamId });

        const first = yield* recordBrief(threadId, "brief:1", runId, {
          goal: "Ship feature X",
          doneWhen: ["Tests pass"],
          limits: "No mobile changes",
          plan: "Plan v1",
        });
        assert.equal(first.storedEvents.length, 1);
        assert.equal(first.storedEvents[0]?.event.type, "thread.metadata-updated");
        const brief1 = (yield* orchestrator.getThreadProjection(threadId)).thread.teamBrief!;
        assert.equal(brief1.recordedInRunId, runId);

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

        const unchanged = yield* recordBrief(threadId, "brief:2", runId, {
          goal: "  Ship feature X  ",
          doneWhen: [" Tests pass "],
          limits: "  No mobile changes ",
          plan: " Plan v1 ",
        });
        assert.equal(unchanged.storedEvents.length, 0);
        const afterUnchanged = (yield* orchestrator.getThreadProjection(threadId)).thread
          .teamBrief!;
        assert.equal(afterUnchanged.revisionId, brief1.revisionId);

        const changed = yield* recordBrief(threadId, "brief:3", runId, {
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
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId, { agentTeamId: teamId });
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

      yield* recordBrief(threadId, "brief:retry-unlock", runId, {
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
      });
      const projection = yield* orchestrator.getThreadProjection(threadId);
      assert.equal(projection.subagents.length, 1);
      const subagent = projection.subagents[0]!;
      assert.equal(subagent.role, "research");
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
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId, { agentTeamId: teamId });
      yield* recordBrief(threadId, "brief:parallel", runId);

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
          agentTeamId: teamId,
        });
        yield* recordBrief(threadId, "brief:writer", runId);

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
      const { runId, nodeId } = yield* startParentWithActiveRun(threadId, { agentTeamId: teamId });
      const parent = { parentThreadId: threadId, parentRunId: runId, parentNodeId: nodeId };
      yield* delegate({ ...parent, commandId: "del:other", role: "general", task: "Anything" });
      const [other] = (yield* orchestrator.getThreadProjection(threadId)).subagents;
      assert.equal(other?.role, "general");
      assert.equal(other?.prompt, "Anything");
      assert.isUndefined(other?.briefRevisionId);

      yield* recordBrief(threadId, "brief:other", runId);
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
        role: "review",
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
          agentTeamId: teamId,
        });
        yield* recordBrief(threadId, "brief:followups", runId);
        const parent = { parentThreadId: threadId, parentRunId: runId, parentNodeId: nodeId };
        const reader = { ...parent, role: "research", access: "read-only", task: "Read" } as const;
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
});
