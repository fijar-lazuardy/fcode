import {
  type AgentTeam,
  type AgentTeamBrief,
  AgentTeamId,
  DEFAULT_SERVER_SETTINGS,
  NodeId,
  type OrchestrationV2Subagent,
  ProjectId,
  ProviderDriverKind,
  ProviderInstanceId,
  RunId,
  RuntimeRequestId,
  type ServerConfig,
  ThreadId,
} from "@t3tools/contracts";
import { describe, expect, it } from "vite-plus/test";

import * as Teams from "./agentTeams.ts";
import { v2Now, v2Projection } from "./orchestrationV2TestFixtures.ts";

const model = (name: string) => ({
  instanceId: ProviderInstanceId.make("claude"),
  model: name,
});
const id = (value: string) => AgentTeamId.make(value);
const team: AgentTeam = {
  ...Teams.newAgentTeam(model("opus")),
  name: "Mixed",
  roles: {
    research: { modelSelection: model("haiku"), instructions: "Look" },
    implementation: { modelSelection: model("sonnet") },
    review: { modelSelection: model("haiku") },
  },
};
// What a newer server has and this build does not know.
const newer = Object.assign({ ...team }, { addedLater: true });

const task = (over: Partial<OrchestrationV2Subagent>) =>
  ({
    id: NodeId.make("task"),
    origin: "app_owned",
    childThreadId: ThreadId.make("child"),
    status: "completed",
    completedAt: null,
    ...over,
  }) as OrchestrationV2Subagent;

const verdict = (outcome: string) => ({
  outcome,
  checks: [],
  findings: [],
  briefRevisionId: "v1",
});

const nameOf = (selection: { readonly model: string }) => selection.model;

describe("teams", () => {
  it("is hidden without the capability", () => {
    const config = (capabilities: object) =>
      ({ environment: { capabilities } }) as unknown as ServerConfig;
    expect(Teams.supportsAgentTeams(config({ agentTeams: true }))).toBe(true);
    expect(Teams.supportsAgentTeams(config({}))).toBe(false);
    expect(Teams.supportsAgentTeams(null)).toBe(false);
  });

  it("sorts by name without case, then by id", () => {
    const teams = {
      [id("b")]: { ...team, name: "zed" },
      [id("c")]: { ...team, name: "Alpha" },
      [id("a")]: { ...team, name: "alpha" },
    };
    expect(Teams.sortAgentTeams(teams).map((entry) => entry.id)).toEqual(["a", "c", "b"]);
  });

  it("summarises the lead and each model once", () => {
    expect(Teams.teamSummary(team, nameOf)).toBe("opus leads haiku, sonnet");
    expect(Teams.teamSummary({ ...team, roles: {} }, nameOf)).toBe(
      "opus leads, with no one to hand work to",
    );
  });

  it("names roles in order and says which only read", () => {
    expect(Teams.AGENT_TEAM_ROLES.map((role) => Teams.teamRoleName(role))).toEqual([
      "Research",
      "Planning",
      "Implementation",
      "Review",
      "Advisor",
    ]);
    expect(Teams.teamRoleName("designer")).toBe("designer");
    expect(Teams.teamRoleDescription("advisor").unset).toBe("The lead decides alone.");
    expect(Teams.AGENT_TEAM_ROLES.filter((role) => !Teams.isReadOnlyTeamRole(role))).toEqual([
      "implementation",
    ]);
    const enforced = (driver: string) => Teams.enforcesReadOnly(ProviderDriverKind.make(driver));
    expect(["claudeAgent", "codex", "antigravity", "opencode"].every(enforced)).toBe(true);
    expect(enforced("grok")).toBe(false);
  });

  it("lets only listed threads lead", () => {
    const can = (lineage: object) =>
      Teams.threadCanHaveTeam({ lineage: { ...v2Projection.thread.lineage, ...lineage } });
    expect(can({})).toBe(true);
    expect(can({ relationshipToParent: "fork" })).toBe(true);
    expect(can({ relationshipToParent: "subagent" })).toBe(false);
    expect(can({ sideChat: true })).toBe(false);
    expect(can({ workflowStep: true })).toBe(false);
  });

  it("resolves the draft pick, else the project default", () => {
    const projectId = ProjectId.make("p");
    const settings = (over: object) => ({
      ...DEFAULT_SERVER_SETTINGS,
      agentTeams: { [id("m")]: team, [id("solo")]: team },
      defaultAgentTeamId: id("m"),
      ...over,
    });
    const own = (value: AgentTeamId | null) =>
      settings({ projectSettingsOverrides: { [projectId]: { defaultAgentTeamId: value } } });
    const pick = (given: typeof DEFAULT_SERVER_SETTINGS, picked?: AgentTeamId | null) =>
      Teams.resolveDraftAgentTeam(given, projectId, picked)?.id ?? null;
    expect(pick(settings({}))).toBe("m");
    expect(pick(own(id("solo")))).toBe("solo");
    expect(pick(own(null))).toBe(null);
    expect(pick(settings({ defaultAgentTeamId: id("gone") }))).toBe(null);
    expect(pick(settings({}), id("solo"))).toBe("solo");
    expect(pick(settings({}), null)).toBe(null);
    expect(pick(settings({}), id("gone"))).toBe(null);
  });
});

describe("team patches", () => {
  const teams = { [id("m")]: newer };

  it("starts a team with the server's defaults", () => {
    expect(Teams.newAgentTeam(model("opus"))).toEqual({
      name: "New team",
      lead: model("opus"),
      roles: {},
      flow: "auto",
      steps: ["research", "plan", "implementation", "review"],
      planApproval: true,
      maxParallel: 4,
      maxReviewRounds: 2,
    });
  });

  it("edits the whole stored team and drops one that is gone", () => {
    const rename = (stored: AgentTeam) => ({ ...stored, name: "Other" });
    expect(Teams.editAgentTeamPatch(teams, id("m"), rename)).toEqual({
      agentTeams: { m: { ...newer, name: "Other" } },
    });
    expect(Teams.editAgentTeamPatch(teams, id("gone"), rename)).toBeNull();
  });

  it("duplicates within 80 characters", () => {
    expect(Teams.duplicateAgentTeamPatch(teams, id("m"), id("n"))).toEqual({
      agentTeams: { n: { ...newer, name: "Mixed copy" } },
    });
    const long = { [id("m")]: { ...team, name: "x".repeat(72) + "😀😀" } };
    const copy = Teams.duplicateAgentTeamPatch(long, id("m"), id("n"))!.agentTeams![id("n")]!;
    expect(copy.name).toBe("x".repeat(72) + "😀 copy");
    expect(copy.name.length).toBeLessThanOrEqual(80);
    expect(Teams.duplicateAgentTeamPatch(teams, id("gone"), id("n"))).toBeNull();
  });

  it("takes a deleted team off as the default", () => {
    expect(Teams.deleteAgentTeamPatch(id("m"), id("m"))).toEqual({
      agentTeams: { m: null },
      defaultAgentTeamId: null,
    });
    expect(Teams.deleteAgentTeamPatch(id("other"), id("m"))).toEqual({ agentTeams: { m: null } });
  });

  it("counts every backup in the summary", () => {
    const withBackups = (count: number): AgentTeam => ({
      ...team,
      roles: {
        ...team.roles,
        review: {
          modelSelection: model("haiku"),
          fallbacks: ["a", "b"].slice(0, count).map(model),
        },
      },
    });
    expect(Teams.teamSummary(withBackups(0), nameOf)).toBe("opus leads haiku, sonnet");
    expect(Teams.teamSummary(withBackups(1), nameOf)).toBe("opus leads haiku, sonnet · 1 backup");
    expect(Teams.teamSummary(withBackups(2), nameOf)).toBe("opus leads haiku, sonnet · 2 backups");
  });

  it("adds, changes, removes and reorders a role's models", () => {
    const names = (value: AgentTeam) =>
      Teams.teamRoleModels(value, "research").map((selection) => selection.model);
    const stored: AgentTeam = {
      ...team,
      roles: {
        research: Object.assign(
          {
            modelSelection: { ...model("haiku"), options: [{ id: "effort", value: "low" }] },
            instructions: "Look",
          },
          { addedLater: 1 },
        ),
      },
    };
    let next = Teams.addTeamRoleBackup(stored, "research", model("sonnet"));
    next = Teams.addTeamRoleBackup(next, "research", model("opus"));
    expect(names(next)).toEqual(["haiku", "sonnet", "opus"]);
    expect(Teams.addTeamRoleBackup(next, "research", model("sonnet"))).toBe(next);
    expect(Teams.addTeamRoleBackup(next, "advisor", model("sonnet"))).toBe(next);

    const promoted = Teams.moveTeamRoleModel(next, "research", 2, 0);
    expect(names(promoted)).toEqual(["opus", "haiku", "sonnet"]);
    expect(promoted.roles.research).toMatchObject({
      modelSelection: model("opus"),
      fallbacks: [{ options: [{ id: "effort", value: "low" }] }, model("sonnet")],
      instructions: "Look",
      addedLater: 1,
    });
    expect(names(Teams.removeTeamRoleModel(promoted, "research", 0))).toEqual(["haiku", "sonnet"]);
    // A model already in the list moves there instead of showing twice.
    expect(names(Teams.setTeamRoleModel(promoted, "research", model("sonnet")))).toEqual([
      "sonnet",
      "haiku",
    ]);
    expect(names(Teams.setTeamRoleModelAt(promoted, "research", 2, model("opus")))).toEqual([
      "haiku",
      "opus",
    ]);

    // The server keeps backups a patch leaves out, so the last one goes as [].
    const cleared = Teams.removeTeamRoleModel(
      Teams.removeTeamRoleModel(promoted, "research", 2),
      "research",
      1,
    );
    expect(cleared.roles.research).toMatchObject({ fallbacks: [] });
    expect(Teams.removeTeamRoleModel(cleared, "research", 0).roles).toEqual({});

    const full = Array.from({ length: 10 }, (_, at) => model(`m${at}`)).reduce(
      (value, selection) => Teams.addTeamRoleBackup(value, "research", selection),
      stored,
    );
    expect(names(full)).toHaveLength(Teams.MAX_TEAM_BACKUPS + 1);
  });

  it("knows which servers keep backups", () => {
    const config = (capabilities: object) =>
      ({ environment: { capabilities } }) as unknown as ServerConfig;
    expect(Teams.supportsAgentTeamFallbacks(config({ agentTeamFallbacks: true }))).toBe(true);
    expect(Teams.supportsAgentTeamFallbacks(config({ agentTeams: true }))).toBe(false);
  });

  it("changes a role's model and keeps its instructions and unknown fields", () => {
    const stored = {
      ...newer,
      roles: {
        research: Object.assign({ ...team.roles.research! }, { addedLater: 1 }),
      },
    };
    const changed = Teams.setTeamRoleModel(stored, "research", model("opus"));
    expect(changed).toMatchObject({
      addedLater: true,
      roles: { research: { modelSelection: model("opus"), instructions: "Look", addedLater: 1 } },
    });
    expect(Teams.setTeamRoleModel(changed, "research", null).roles).toEqual({});
    expect(Teams.setTeamRoleInstructions(changed, "research", "  ").roles.research).toEqual({
      modelSelection: model("opus"),
      addedLater: 1,
    });
    expect(
      Teams.setTeamRoleInstructions(changed, "research", " New ").roles.research,
    ).toMatchObject({ instructions: "New", addedLater: 1 });
    expect(Teams.setTeamRoleInstructions(changed, "advisor", "Hi")).toBe(changed);
  });
});

const brief: AgentTeamBrief = {
  revisionId: "v1",
  goal: "Let people sign in",
  doneWhen: ["The login page works", "Tests pass"],
  limits: "No new dependencies",
  plan: "1. Add a form.",
  pendingApprovalRequestId: RuntimeRequestId.make("q1"),
  updatedAt: "2026-12-25T10:00:00.000Z",
};

describe("team brief", () => {
  const texts = Teams.teamBriefTexts(brief);

  it("sends an edit trimmed and without empty parts", () => {
    const edited = {
      ...texts,
      goal: " By mail ",
      checks: "Mail works\n\n  Tests pass  \n",
      limits: "",
    };
    expect(Teams.teamBriefChanged(edited, brief)).toBe(true);
    expect(Teams.teamBriefEdit(edited, brief)).toEqual({
      goal: "By mail",
      doneWhen: ["Mail works", "Tests pass"],
      plan: "1. Add a form.",
    });
    expect(Teams.teamBriefChanged({ ...texts, goal: `${texts.goal}  ` }, brief)).toBe(false);
  });

  it("keeps untouched checks of many lines", () => {
    const was = { ...brief, doneWhen: ["a line\n".repeat(21).trim()] };
    const edited = { ...Teams.teamBriefTexts(was), goal: "Mine" };
    expect(Teams.teamBriefProblem(edited, was)).toBeNull();
    expect(Teams.teamBriefEdit(edited, was).doneWhen).toEqual(was.doneWhen);
  });

  it.each([
    [{ goal: "  " }, "Write a goal."],
    [{ goal: "x".repeat(1001) }, "The goal can have at most 1000 characters."],
    [{ goal: "😀".repeat(501) }, "The goal can have at most 1000 characters."],
    [{ checks: "\n" }, "Add at least one check."],
    [{ checks: "x\n".repeat(21) }, "There can be at most 20 checks."],
    [{ checks: "x".repeat(501) }, "A check can have at most 500 characters."],
    [{ limits: "x".repeat(2001) }, "The limits can have at most 2000 characters."],
    [{ plan: "" }, "Write a plan."],
    [{ plan: "x".repeat(8001) }, "The plan can have at most 8000 characters."],
    [{ goal: "x".repeat(1000), plan: "x".repeat(8000) }, null],
  ])("says why the server would not take %#", (over, problem) => {
    expect(Teams.teamBriefProblem({ ...texts, ...over }, brief)).toBe(problem);
  });

  it("knows its own question", () => {
    expect(Teams.isTeamPlanRequest(brief, "q1")).toBe(true);
    expect(Teams.isTeamPlanRequest(brief, "q2")).toBe(false);
    expect(Teams.isTeamPlanRequest(null, "q1")).toBe(false);
  });

  const decided = (status: string, teamId = "m", revisionId = "v1") => ({
    ...brief,
    pendingApprovalRequestId: undefined,
    decision: {
      revisionId,
      status,
      teamId,
      afterRunId: RunId.make("r1"),
      decidedAt: brief.updatedAt,
    },
  });
  const status = (
    teamBrief: AgentTeamBrief | null,
    { asked = false, runStatus = "completed", asks = true } = {},
  ) =>
    Teams.teamPlanStatus(
      {
        thread: { agentTeamId: id("m"), teamBrief },
        runs: [{ id: RunId.make("r1"), status: runStatus }],
        runtimeRequests: asked ? [{ id: "q1", status: "pending" }] : [],
        turnItems: asked ? [{ type: "user_input_request", requestId: "q1", runId: "r1" }] : [],
      } as never,
      { planApproval: asks },
    );

  it("says where the plan stands", () => {
    expect(status(brief, { asked: true })).toBe("waiting");
    expect(status(decided("approved"))).toBe("approved");
    expect(status(decided("changes_requested"))).toBe("changes_requested");
    expect(status(decided("approved", "old"))).toBe("not_approved");
    expect(status(decided("approved", "m", "v0"))).toBe("not_approved");
    expect(status(decided("something_new"))).toBe("not_approved");
    // Dismissed, and the question is gone.
    expect(status({ ...brief, pendingApprovalRequestId: undefined })).toBe("not_approved");
    expect(status(brief)).toBe("not_approved");
    // Rewound past the approval, or past the question.
    expect(status(decided("approved"), { runStatus: "rolled_back" })).toBe("not_approved");
    expect(status(brief, { asked: true, runStatus: "rolled_back" })).toBe("not_approved");
    expect(status(brief, { asks: false })).toBeNull();
    expect(status(null)).toBeNull();
    expect(Teams.teamPlanStatusText("waiting")).toBe("Waiting for you");
  });
});

describe("team progress wording", () => {
  it("words steps, rounds and verdicts", () => {
    expect(Teams.teamStepStateText("todo")).toBe("to do");
    expect(Teams.teamStepStateText("paused")).toBe("paused");
    expect([0, 1, 2].map((limit) => Teams.teamRoundsText(limit))).toEqual([
      "This team allows no fix after a failed review. Reply to let it go on.",
      "The lead used its one fix round. Reply to let it go on.",
      "The lead used its 2 fix rounds. Reply to let it go on.",
    ]);
    expect(Teams.teamVerdictText("missing")).toBe("No verdict");
    expect(Teams.teamVerdictText("new")).toBeNull();
    expect(Teams.teamCheckStatusText("not_verified")).toBe("Not verified");
    expect(Teams.teamCheckStatusText("missing")).toBe("missing");
  });
});

describe("a child's task", () => {
  const child = { id: ThreadId.make("child") };

  it("has the first task's role, the newest verdict and its own model", () => {
    const tasks = [
      task({ id: NodeId.make("1"), role: "review", modelSelection: model("a") }),
      task({ id: NodeId.make("2"), role: "general", reviewVerdict: verdict("fail") }),
      task({
        id: NodeId.make("3"),
        modelSelection: model("b"),
        reviewVerdict: verdict("pass"),
      }),
      task({ id: NodeId.make("4") }),
    ];
    expect(Teams.teamChildTask(tasks, child)).toEqual({
      role: "review",
      modelSelection: model("b"),
      verdict: verdict("pass"),
      verdictTaskId: "3",
    });
    expect(
      Teams.teamChildTask(tasks, { ...child, modelSelection: model("own") })?.modelSelection,
    ).toEqual(model("own"));
  });

  it("is none without a role or for another thread", () => {
    expect(Teams.teamChildTask([task({}), task({ role: "review" })], child)).toBeNull();
    expect(Teams.teamChildTask([task({ role: "review", origin: "provider_native" })], child)).toBe(
      null,
    );
    expect(Teams.teamChildTask([task({ role: "review" })], { id: ThreadId.make("x") })).toBe(null);
  });
});

describe("team progress key", () => {
  const request = { id: "q", kind: "user_input", status: "pending" };
  const thread = {
    ...v2Projection,
    thread: { ...v2Projection.thread, agentTeamId: id("m"), teamBrief: decided() },
    runs: [{ id: "r1", status: "running" }],
    messages: [{ id: "m1", text: "Hel", updatedAt: v2Now }],
    runtimeRequests: [request],
    subagents: [task({ status: "running" })],
  } as never as typeof v2Projection;
  function decided() {
    return {
      ...brief,
      decision: {
        revisionId: "v1",
        status: "approved",
        teamId: "m",
        afterRunId: RunId.make("r1"),
        decidedAt: brief.updatedAt,
      },
    };
  }
  const key = (over: object = {}, withTeam: AgentTeam = team, hasThread = true) =>
    Teams.teamProgressKey({
      thread: { ...thread, ...over },
      team: withTeam,
      hasThread: () => hasThread,
    });
  const before = key();

  it("stays while text streams", () => {
    expect(
      key({
        messages: [{ id: "m1", text: "Hello there", updatedAt: v2Now }],
        turnItems: [{ type: "assistant_message", text: "Hello there" }],
      }),
    ).toBe(before);
  });

  it.each([
    ["team", { thread: { ...thread.thread, agentTeamId: id("other") } }],
    ["archive", { thread: { ...thread.thread, archivedAt: v2Now } }],
    ["skips", { thread: { ...thread.thread, teamSkips: [{ step: "plan" }] } }],
    ["decision", { thread: { ...thread.thread, teamBrief: null } }],
    ["run status", { runs: [{ id: "r1", status: "completed" }] }],
    ["new message", { messages: [...thread.messages, { id: "m2" }] }],
    ["answered request", { runtimeRequests: [{ ...request, status: "resolved" }] }],
    ["task status", { subagents: [task({ status: "failed" })] }],
    ["task end", { subagents: [task({ status: "running", completedAt: v2Now })] }],
    ["verdict", { subagents: [task({ status: "running", reviewVerdict: verdict("pass") })] }],
  ])("changes with the %s", (_, over) => {
    expect(key(over)).not.toBe(before);
  });

  it("changes with the team's settings and a deleted child", () => {
    expect(key({}, { ...team, maxReviewRounds: 3 })).not.toBe(before);
    expect(key({}, team, false)).not.toBe(before);
  });

  it("ignores what the server's rules do not read", () => {
    expect(
      key({
        runtimeRequests: [request, { id: "a", kind: "command", status: "pending" }],
        subagents: [...thread.subagents, task({ origin: "provider_native" })],
      }),
    ).toBe(before);
  });
});
