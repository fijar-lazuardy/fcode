import { assert, describe, it } from "@effect/vitest";
import { type AgentTeam, AgentTeamId, NodeId, RunId, ThreadId } from "@t3tools/contracts";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";

import {
  currentTeamPiece,
  type TeamFlowHistory,
  type TeamFlowRequest,
  type TeamFlowTask,
  loadTeamDelegationRefusal,
  teamDelegationRefusal,
  teamStepSkipRefusal,
} from "./agentTeamFlow.ts";

const member = { modelSelection: { instanceId: "codex" as never, model: "gpt-5" } };
const teamId = AgentTeamId.make("team");
const auto: AgentTeam = {
  name: "Core",
  lead: member.modelSelection,
  roles: {
    research: member,
    plan: member,
    implementation: member,
    review: member,
    advisor: member,
  },
  flow: "auto",
  steps: ["research", "plan", "implementation", "review"],
  planApproval: false,
  maxParallel: 4,
  maxReviewRounds: 2,
};
const fixed: AgentTeam = { ...auto, flow: "fixed" };

const thread: TeamFlowRequest["thread"] = { agentTeamId: teamId };
const run = RunId.make("run:1");

/** A completed task, started at `at` and ended one tick later. */
const task = (role: string, at: number, extra: Partial<TeamFlowTask> = {}): TeamFlowTask => ({
  id: NodeId.make(`task:${role}:${at}`),
  runId: run,
  childThreadId: ThreadId.make(`child:${role}:${at}`),
  role,
  access: role === "implementation" || role === "general" ? "write" : "read-only",
  remote: false,
  createdBy: "agent",
  status: "completed",
  startedAt: at,
  completedAt: at + 1,
  reviewOutcome: role === "review" ? "pass" : undefined,
  ...extra,
});
const failed = (at: number, outcome = "fail") => task("review", at, { reviewOutcome: outcome });
const fix = (at: number, extra: Partial<TeamFlowTask> = {}) => task("implementation", at, extra);

const userMessage = (
  createdAt: number,
  extra: Partial<TeamFlowHistory["messages"][number]> = {},
): TeamFlowHistory["messages"][number] => ({
  runId: run,
  createdAt,
  decision: false,
  commandText: undefined,
  attachments: 0,
  ...extra,
});
const history = (
  messages: TeamFlowHistory["messages"] = [],
  runs: TeamFlowHistory["runs"] = [],
): TeamFlowHistory => ({
  runs: [{ id: run, status: "completed", startedAt: 0 }, ...runs],
  messages,
});

const refusal = (
  input: {
    readonly team?: AgentTeam | undefined;
    readonly thread?: TeamFlowRequest["thread"] | undefined;
    readonly tasks?: ReadonlyArray<TeamFlowTask> | undefined;
    readonly role?: string | undefined;
    readonly writable?: boolean | undefined;
  },
  rows: TeamFlowHistory = history(),
) =>
  teamDelegationRefusal(
    {
      team: input.team ?? auto,
      thread: input.thread ?? thread,
      tasks: input.tasks ?? [],
      role: "role" in input ? input.role : "implementation",
      writable: input.writable ?? true,
    },
    rows,
  );

const rounds = (maxReviewRounds: number) => ({ ...auto, maxReviewRounds });

describe("agentTeamFlow rounds", () => {
  it.each([
    { limit: 0, fixes: 0, refused: true },
    { limit: 1, fixes: 0, refused: false },
    { limit: 1, fixes: 1, refused: true },
    { limit: 2, fixes: 1, refused: false },
    { limit: 2, fixes: 2, refused: true },
  ])("limit $limit after $fixes fixes", ({ limit, fixes, refused }) => {
    const tasks = [failed(10), ...Array.from({ length: fixes }, (_, index) => fix(20 + index * 5))];
    assert.equal(refusal({ team: rounds(limit), tasks }) !== undefined, refused);
  });

  it("says what failed, how many were started and what the lead can do", () => {
    assert.equal(
      refusal({ team: rounds(1), tasks: [failed(10), fix(20)] }),
      "A review failed, and this team allows at most 1 further task that can change files before the user steps in (1 started). Do not start another. Tell the user what the review found and ask how to go on; their reply lets you hand out work again. Read-only roles can still run.",
    );
  });

  it("never holds read-only work", () => {
    for (const role of ["review", "research", "advisor"]) {
      assert.isUndefined(refusal({ team: rounds(0), tasks: [failed(10)], role, writable: false }));
    }
  });

  it("counts not_verified as failed, and neither passes nor fails on missing", () => {
    const team = rounds(0);
    assert.isDefined(refusal({ team, tasks: [failed(10, "not_verified")] }));
    assert.isUndefined(refusal({ team, tasks: [failed(10, "missing")] }));
    assert.isDefined(refusal({ team, tasks: [failed(10), failed(20, "missing")] }));
    assert.isUndefined(
      refusal({ team, tasks: [task("review", 10, { reviewOutcome: undefined })] }),
    );
  });

  it("counts writing tasks of any role and end, also remote, but not the user's", () => {
    const team = rounds(1);
    for (const extra of [
      { status: "cancelled" },
      { status: "failed" },
      { status: "interrupted" },
      { status: "running" },
      { role: "general" },
      { role: undefined, access: undefined },
      { role: "review", access: undefined, remote: true, reviewOutcome: undefined },
    ] satisfies ReadonlyArray<Partial<TeamFlowTask>>) {
      assert.isDefined(refusal({ team, tasks: [failed(10), fix(20, extra)] }));
    }
    for (const createdBy of ["user", "system"]) {
      assert.isUndefined(refusal({ team, tasks: [failed(10), fix(20, { createdBy })] }));
    }
    assert.isUndefined(
      refusal({
        team,
        tasks: [failed(10), fix(20, { role: "research", access: undefined })],
      }),
    );
    assert.isUndefined(refusal({ team, tasks: [fix(5), failed(10)] }));
  });

  it("counts a writer started while the failing review ran, or at the same instant", () => {
    const team = rounds(1);
    assert.isDefined(refusal({ team, tasks: [failed(10), fix(10)] }));
    assert.isDefined(refusal({ team, tasks: [failed(10), fix(11)] }));
  });

  it("starts over on a passed review, but not one that ended at the same instant", () => {
    const team = rounds(0);
    assert.isUndefined(refusal({ team, tasks: [failed(10), task("review", 20)] }));
    assert.isDefined(refusal({ team, tasks: [failed(10), task("review", 10)] }));
  });

  it("starts over on a user message or plan decision after the failed review ended", () => {
    const team = rounds(0);
    const tasks = [failed(10)];
    assert.isUndefined(refusal({ team, tasks }, history([userMessage(12)])));
    assert.isUndefined(refusal({ team, tasks }, history([userMessage(12, { decision: true })])));
    // Written while the review was still running, or at the very instant it ended.
    assert.isDefined(refusal({ team, tasks }, history([userMessage(10)])));
    assert.isDefined(refusal({ team, tasks }, history([userMessage(11)])));
    assert.isUndefined(
      refusal(
        {
          team,
          tasks,
          thread: {
            agentTeamId: teamId,
            teamBrief: {
              decision: { decidedAt: DateTime.formatIso(DateTime.makeUnsafe(12)), afterRunId: run },
            } as never,
          },
        },
        history(),
      ),
    );
  });

  it("ignores messages that were rewound, queued, withdrawn or commands", () => {
    const team = rounds(0);
    const tasks = [failed(10)];
    const extraRuns = (status: "rolled_back" | "queued" | "cancelled") => [
      { id: RunId.make("run:2"), status, startedAt: null },
    ];
    for (const status of ["rolled_back", "queued", "cancelled"] as const) {
      const message = userMessage(12, { runId: "run:2" });
      assert.isDefined(refusal({ team, tasks }, history([message], extraRuns(status))), status);
    }
    assert.isDefined(
      refusal({ team, tasks }, history([userMessage(12, { commandText: "/compact" })])),
    );
    assert.isUndefined(
      refusal({ team, tasks }, history([userMessage(12, { commandText: "/tmp is full" })])),
    );
  });

  it("drops a failed review and counted fixes whose run was rewound", () => {
    const rewound = RunId.make("run:2");
    const rows = history([], [{ id: rewound, status: "rolled_back", startedAt: 0 }]);
    const team = rounds(1);
    assert.isUndefined(
      refusal({ team, tasks: [{ ...failed(10), runId: rewound }, fix(20)] }, rows),
    );
    assert.isUndefined(refusal({ team, tasks: [failed(10), fix(20, { runId: rewound })] }, rows));
  });

  it.effect("reads no history for an Auto team without a failed review", () =>
    Effect.gen(function* () {
      const result = yield* loadTeamDelegationRefusal(
        { team: auto, thread, tasks: [task("review", 1)], role: "implementation", writable: true },
        Effect.die("history read"),
      );
      assert.isUndefined(result);
    }),
  );
});

describe("agentTeamFlow order", () => {
  const research = task("research", 1);
  const plan = task("plan", 3);
  const built = fix(5);
  const reviewed = task("review", 7);

  it("lets each step start once the earlier ones completed", () => {
    const allowed = (role: string, tasks: ReadonlyArray<TeamFlowTask>) =>
      refusal({ team: fixed, role, tasks, writable: role === "implementation" }) === undefined;
    assert.isTrue(allowed("research", []));
    assert.isFalse(allowed("plan", []));
    assert.isTrue(allowed("plan", [research]));
    assert.isFalse(allowed("implementation", [research]));
    assert.isTrue(allowed("implementation", [research, plan]));
    assert.isFalse(allowed("review", [research, plan]));
    assert.isTrue(allowed("review", [research, plan, built]));
    // Redoing an earlier or the same step.
    assert.isTrue(allowed("research", [research, plan, built]));
    assert.isTrue(allowed("implementation", [research, plan, built]));
  });

  it("does not count a failed, cancelled, interrupted or running step", () => {
    for (const status of ["failed", "cancelled", "interrupted", "running"] as const) {
      assert.equal(
        refusal({ team: fixed, role: "plan", tasks: [{ ...research, status }], writable: false }),
        'This team follows its steps in order, and the "plan" role waits for: research. Delegate the "research" role and wait for it to succeed first, or ask the user to skip that step.',
      );
    }
  });

  it("holds other writers like implementation, and never the advisor or other readers", () => {
    for (const role of ["general", "test", "design", undefined]) {
      assert.include(refusal({ team: fixed, role }), "a task that can change files waits for");
      assert.isUndefined(refusal({ team: fixed, role, tasks: [research, plan] }));
      assert.isUndefined(refusal({ team: fixed, role, writable: false }));
    }
    assert.isUndefined(refusal({ team: fixed, role: "advisor", writable: false }));
    assert.isUndefined(refusal({ team: fixed, role: "advisor", writable: true }));
  });

  it("does not wait for a role that is not set up or not in the steps", () => {
    const noPlan = { ...fixed, roles: { research: member, implementation: member } };
    assert.isUndefined(refusal({ team: noPlan, tasks: [research] }));
    // Asked for all the same, it keeps its place in the order.
    assert.isDefined(refusal({ team: noPlan, role: "plan", writable: false }));
    const leadBuilds = { ...fixed, roles: { research: member, review: member } };
    for (const role of ["implementation", "general"]) {
      assert.include(refusal({ team: leadBuilds, role }), "waits for: research.");
    }
    const noImplementationStep = { ...fixed, steps: ["research", "review"] as const };
    assert.isUndefined(refusal({ team: noImplementationStep }));
    assert.isUndefined(refusal({ team: noImplementationStep, role: "general" }));
  });

  it("takes a passed, unverified, old or remote review, but no failed or missing one", () => {
    const steps = { ...fixed, steps: ["review", "research"] as const };
    const waits = (extra: Partial<TeamFlowTask>) =>
      refusal({
        team: steps,
        role: "research",
        writable: false,
        tasks: [task("review", 1, extra)],
      }) !== undefined;
    assert.isFalse(waits({}));
    assert.isFalse(waits({ reviewOutcome: "not_verified" }));
    assert.isFalse(waits({ reviewOutcome: undefined, access: undefined }));
    assert.isTrue(waits({ reviewOutcome: "fail" }));
    assert.isTrue(waits({ reviewOutcome: "missing" }));
    // A follow-up to a reviewer.
    assert.isTrue(waits({ reviewOutcome: undefined }));
  });

  it("lets a fix round go straight to implementation and review", () => {
    const tasks = [research, plan, built, failed(7)];
    assert.isUndefined(refusal({ team: fixed, tasks }));
    assert.isUndefined(refusal({ team: fixed, role: "review", writable: false, tasks }));
  });

  it("starts the steps again on the first message after the piece ended", () => {
    const tasks = [research, plan, built, reviewed];
    // Messages before the end, or at its instant, do not restart it.
    assert.isUndefined(refusal({ team: fixed, tasks }, history([userMessage(2), userMessage(8)])));
    const next = history([userMessage(9)]);
    assert.include(refusal({ team: fixed, tasks }, next), "waits for: research, plan");
    assert.isUndefined(
      refusal({ team: fixed, tasks: [...tasks, task("research", 9), task("plan", 11)] }, next),
    );
    // A plan decision is not a message.
    assert.isUndefined(
      refusal({ team: fixed, tasks }, history([userMessage(9, { decision: true })])),
    );
  });

  const skip = (step: string, at: number, extra = {}) => ({
    step,
    teamId: teamId as string,
    afterRunId: run,
    skippedAt: DateTime.formatIso(DateTime.makeUnsafe(at)),
    ...extra,
  });

  it("ends when a clock stepped back during the last step", () => {
    const team = { ...fixed, steps: ["review"] as const };
    const tasks = [task("review", 200, { completedAt: 199 })];
    const piece = currentTeamPiece({ team, thread, tasks }, history([userMessage(200)]));
    assert.equal(piece.finishedAt, 200);
  });

  it("keeps a skip made after a finished piece for the next message", () => {
    const tasks = [research, plan, built, reviewed];
    const piece = (messages: ReadonlyArray<number>) =>
      currentTeamPiece(
        { team: fixed, thread: { ...thread, teamSkips: [skip("research", 9)] }, tasks },
        history(messages.map((at) => userMessage(at))),
      );
    assert.equal(piece([]).finishedAt, 8);
    assert.deepEqual([...piece([10]).done], ["research"]);
    assert.deepEqual([...piece([10, 12]).done], ["research"]);
  });

  it.effect("tells the lead a step is skipped, unless it was done or the piece is over", () =>
    Effect.gen(function* () {
      const asks = (tasks: ReadonlyArray<TeamFlowTask>, messages: ReadonlyArray<number> = []) =>
        loadTeamDelegationRefusal(
          {
            team: fixed,
            thread: { ...thread, teamSkips: [skip("research", 2)] },
            tasks,
            role: "research",
            writable: false,
          },
          Effect.succeed(history(messages.map((at) => userMessage(at)))),
        );
      assert.include(yield* asks([]), 'The user skipped the "research" step');
      assert.isUndefined(yield* asks([research]));
      assert.isUndefined(yield* asks([plan, built, reviewed], [9]));
    }),
  );

  it("drops skips of an earlier piece, of another team and of a rewound run", () => {
    const done = (teamSkips: ReadonlyArray<ReturnType<typeof skip>>, rows = history()) => [
      ...currentTeamPiece({ team: fixed, thread: { ...thread, teamSkips }, tasks: [] }, rows).done,
    ];
    assert.deepEqual(done([skip("research", 1)]), ["research"]);
    assert.deepEqual(done([skip("research", 1, { teamId: "other" })]), []);
    assert.deepEqual(
      done(
        [skip("research", 1, { afterRunId: RunId.make("run:2") })],
        history([], [{ id: RunId.make("run:2"), status: "rolled_back", startedAt: 0 }]),
      ),
      [],
    );
    const whole = ["research", "plan", "implementation", "review"].map((step) => skip(step, 1));
    // Every step skipped: free for the message that follows, and only that one.
    assert.equal(done(whole).length, 4);
    assert.equal(done(whole, history([userMessage(2)])).length, 4);
    assert.deepEqual(done(whole, history([userMessage(2), userMessage(3)])), []);
  });

  it("does not end a piece on a skip of the last step alone", () => {
    const { finishedAt, done } = currentTeamPiece(
      { team: fixed, thread: { ...thread, teamSkips: [skip("review", 1)] }, tasks: [] },
      history([userMessage(2)]),
    );
    assert.isNull(finishedAt);
    assert.deepEqual([...done], ["review"]);
  });

  it("refuses to skip without a Fixed team that has the step", () => {
    assert.include(teamStepSkipRefusal(undefined, "plan"), "does not lead an agent team");
    assert.include(teamStepSkipRefusal(auto, "plan"), "runs in Auto");
    assert.include(teamStepSkipRefusal(fixed, "advisor"), 'no "advisor" step');
    assert.isUndefined(teamStepSkipRefusal(fixed, "plan"));
  });
});
