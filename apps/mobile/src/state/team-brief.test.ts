import { makeThreadRequestsResolvedAnnouncer } from "@t3tools/client-runtime/state/thread-requests";
import type { AgentTeamBrief, EnvironmentId, RuntimeRequestId, ThreadId } from "@t3tools/contracts";
import { AsyncResult } from "effect/reactivity";
import * as Cause from "effect/Cause";
import { describe, expect, it } from "vite-plus/test";

import { scopedThreadKey } from "../lib/scopedEntities";
import { appAtomRegistry } from "./atom-registry";
import {
  currentTeamBriefDraft,
  isLongTeamPlan,
  newTeamBriefDraft,
  seeNewTeamPlan,
  sendTeamBriefAnswer,
  setTeamBriefDraft,
  teamBriefAnswerInput,
  teamBriefAnswersAtom,
  teamBriefDraftsAtom,
  teamPlanBrief,
  teamPlanPreview,
  type TeamBriefDraft,
} from "./team-brief";

const environmentId = "env-team-brief" as EnvironmentId;
const threadId = "thread-team-brief" as ThreadId;
const threadKey = scopedThreadKey(environmentId, threadId);
const requestId = "request-1" as RuntimeRequestId;
const brief: AgentTeamBrief = {
  revisionId: "rev-1",
  goal: "Ship it",
  doneWhen: ["Tests pass", "Docs\nupdated"],
  plan: "Do it",
  updatedAt: "2026-01-01T00:00:00.000Z",
  pendingApprovalRequestId: requestId,
};
const revised: AgentTeamBrief = { ...brief, revisionId: "rev-2", goal: "Ship it twice" };
const storedDraft = () => appAtomRegistry.get(teamBriefDraftsAtom)[threadKey];
const storedAnswer = () => appAtomRegistry.get(teamBriefAnswersAtom)[threadKey];
const edit = (draft: TeamBriefDraft, goal: string) => ({
  ...draft,
  texts: { ...draft.texts, goal },
});

describe("which card a request shows", () => {
  const input = { supported: true, brief, requestId, answer: undefined };

  it("is the brief's only for the request that waits on it", () => {
    expect(teamPlanBrief(input)).toBe(brief);
    expect(teamPlanBrief({ ...input, requestId: "other" as RuntimeRequestId })).toBeNull();
    expect(teamPlanBrief({ ...input, requestId: null })).toBeNull();
  });

  it("is the question until the brief arrives, or without the capability", () => {
    // A child thread has no brief of its own, so its questions stay questions.
    expect(teamPlanBrief({ ...input, brief: null })).toBeNull();
    expect(teamPlanBrief({ ...input, supported: false })).toBeNull();
  });

  it("stays while an answer is on its way, and not after a refusal", () => {
    const { pendingApprovalRequestId: _moved, ...answered } = brief;
    const answer = { requestId, brief, pending: true, error: null };
    expect(teamPlanBrief({ ...input, brief: answered, answer })).toBe(brief);
    expect(
      teamPlanBrief({ ...input, brief: answered, answer: { ...answer, pending: false } }),
    ).toBeNull();
  });
});

describe("drafts and newer plans", () => {
  it("takes over the newer plan while untouched", () => {
    for (const editing of [true, false]) {
      const draft = newTeamBriefDraft(brief, requestId, editing);
      expect(currentTeamBriefDraft(draft, revised, requestId)?.base).toBe(revised);
    }
  });

  it("keeps what the user wrote", () => {
    const edited = edit(newTeamBriefDraft(brief, requestId, true), "Mine");
    expect(currentTeamBriefDraft(edited, revised, requestId)).toBe(edited);
    const feedback = { ...newTeamBriefDraft(brief, requestId, false), feedback: "No" };
    expect(currentTeamBriefDraft(feedback, revised, requestId)).toBe(feedback);
  });
});

describe("seeing the newer plan", () => {
  it("keeps written feedback, ready to send against the new revision", () => {
    const draft = { ...newTeamBriefDraft(brief, requestId, false), feedback: "Smaller" };
    const next = "request-2" as RuntimeRequestId;
    const seen = seeNewTeamPlan(draft, revised, next);
    expect(seen).toMatchObject({
      requestId: next,
      base: revised,
      feedback: "Smaller",
      editing: false,
    });
    expect(teamBriefAnswerInput(threadId, revised, "request_changes", seen)).toMatchObject({
      revisionId: "rev-2",
      feedback: "Smaller",
    });
  });

  it("drops an edited version of the old plan", () => {
    const draft = edit(newTeamBriefDraft(brief, requestId, true), "Mine");
    expect(seeNewTeamPlan(draft, revised, requestId)).toBeNull();
  });
});

describe("answer payloads", () => {
  it("sends the brief only when it was really edited", () => {
    const draft = newTeamBriefDraft(brief, requestId, true);
    const plain = { threadId, revisionId: "rev-1", decision: "approve" };
    expect(teamBriefAnswerInput(threadId, brief, "approve", null)).toEqual(plain);
    expect(teamBriefAnswerInput(threadId, brief, "approve", edit(draft, " Ship it "))).toEqual(
      plain,
    );
    expect(teamBriefAnswerInput(threadId, brief, "approve", edit(draft, "Mine"))).toEqual({
      ...plain,
      brief: { goal: "Mine", doneWhen: brief.doneWhen, plan: "Do it" },
    });
  });

  it("sends trimmed feedback", () => {
    const draft = { ...newTeamBriefDraft(brief, requestId, false), feedback: "  Smaller  " };
    expect(teamBriefAnswerInput(threadId, brief, "request_changes", draft)).toEqual({
      threadId,
      revisionId: "rev-1",
      decision: "request_changes",
      feedback: "Smaller",
    });
  });
});

describe("sending and resolving", () => {
  const send = (result: AsyncResult.Success<null> | AsyncResult.Failure<null, string>) =>
    sendTeamBriefAnswer({
      threadKey,
      requestId,
      brief,
      send: async () => result,
      describeError: String,
    });
  const announce = makeThreadRequestsResolvedAnnouncer(environmentId, threadId);

  it("keeps the draft and the reason after a refusal", async () => {
    const draft = edit(newTeamBriefDraft(brief, requestId, true), "Mine");
    setTeamBriefDraft(threadKey, draft);
    await send(AsyncResult.failure(Cause.fail("stale plan")));
    expect(storedDraft()).toBe(draft);
    expect(storedAnswer()).toMatchObject({ pending: false });
    expect(storedAnswer()?.error).toContain("stale plan");
  });

  it("stays pending until the request resolves", async () => {
    setTeamBriefDraft(threadKey, newTeamBriefDraft(brief, requestId, true));
    await send(AsyncResult.success(null));
    expect(storedDraft()).toBeUndefined();
    expect(storedAnswer()).toMatchObject({ pending: true });
    announce([{ id: requestId, status: "resolved" }]);
    expect(storedAnswer()).toBeUndefined();
  });

  it("drops a draft answered elsewhere and keeps one whose plan is being revised", () => {
    setTeamBriefDraft(threadKey, newTeamBriefDraft(brief, requestId, true));
    makeThreadRequestsResolvedAnnouncer(
      environmentId,
      threadId,
    )([{ id: requestId, status: "cancelled" }]);
    expect(storedDraft()).toBeDefined();
    makeThreadRequestsResolvedAnnouncer(
      environmentId,
      threadId,
    )([{ id: requestId, status: "resolved" }]);
    expect(storedDraft()).toBeUndefined();
  });
});

describe("long plans", () => {
  it("folds to the first ten lines that say something", () => {
    const plan = Array.from({ length: 30 }, (_, index) => `line ${index}\n`).join("\n");
    expect(isLongTeamPlan(plan)).toBe(true);
    expect(isLongTeamPlan("short")).toBe(false);
    expect(teamPlanPreview(plan).split("\n").filter(Boolean)).toHaveLength(10);
  });
});
