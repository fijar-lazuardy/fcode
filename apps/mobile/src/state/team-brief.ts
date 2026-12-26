import {
  isTeamPlanRequest,
  teamBriefChanged,
  teamBriefEdit,
  teamBriefTexts,
  type TeamBriefTexts,
} from "@t3tools/client-runtime/state/agent-teams";
import {
  isAtomCommandInterrupted,
  squashAtomCommandFailure,
  type AtomCommandResult,
} from "@t3tools/client-runtime/state/runtime";
import { onThreadRequestsResolved } from "@t3tools/client-runtime/state/thread-requests";
import type {
  AgentTeamBrief,
  OrchestrationV2AnswerTeamBriefInput,
  RuntimeRequestId,
  ThreadId,
} from "@t3tools/contracts";
import { Atom } from "effect/reactivity";

import { scopedThreadKey } from "../lib/scopedEntities";
import { appAtomRegistry } from "./atom-registry";

// The rules of the Go desktop's plan card (desktop/internal/app/teambrief.go).

/** What the user is writing about a plan: their own version of it, or what to change. */
export interface TeamBriefDraft {
  readonly requestId: RuntimeRequestId;
  /** The revision it was begun on, or the newer one the user chose to keep it against. */
  readonly base: AgentTeamBrief;
  readonly editing: boolean;
  readonly texts: TeamBriefTexts;
  readonly feedback: string;
}

export interface TeamBriefAnswer {
  readonly requestId: RuntimeRequestId;
  /** The plan that was answered, as the server moves on before the request resolves. */
  readonly brief: AgentTeamBrief;
  /** True while on its way, and after it was taken until the request resolves. */
  readonly pending: boolean;
  readonly error: string | null;
}

export const teamBriefDraftsAtom = Atom.make<Record<string, TeamBriefDraft>>({}).pipe(
  Atom.keepAlive,
  Atom.withLabel("mobile:team-brief-drafts"),
);

export const teamBriefAnswersAtom = Atom.make<Record<string, TeamBriefAnswer>>({}).pipe(
  Atom.keepAlive,
  Atom.withLabel("mobile:team-brief-answers"),
);

function setEntry<T>(
  atom: Atom.Writable<Record<string, T>>,
  key: string,
  value: T | undefined,
): void {
  const current = appAtomRegistry.get(atom);
  if (current[key] === value) return;
  const { [key]: _previous, ...rest } = current;
  appAtomRegistry.set(atom, value === undefined ? rest : { ...rest, [key]: value });
}

export function newTeamBriefDraft(
  brief: AgentTeamBrief,
  requestId: RuntimeRequestId,
  editing: boolean,
): TeamBriefDraft {
  return { requestId, base: brief, editing, texts: teamBriefTexts(brief), feedback: "" };
}

export function setTeamBriefDraft(threadKey: string, draft: TeamBriefDraft | null): void {
  setEntry(teamBriefDraftsAtom, threadKey, draft ?? undefined);
}

export function clearTeamBriefError(threadKey: string): void {
  if (appAtomRegistry.get(teamBriefAnswersAtom)[threadKey]?.pending === false) {
    setEntry(teamBriefAnswersAtom, threadKey, undefined);
  }
}

/** Words of the user's own, which a newer plan may not replace. */
function written(draft: TeamBriefDraft): boolean {
  return draft.editing
    ? teamBriefChanged(draft.texts, draft.base)
    : draft.feedback.trim().length > 0;
}

/** A draft with nothing written takes over the newer plan. */
export function currentTeamBriefDraft(
  draft: TeamBriefDraft | undefined,
  brief: AgentTeamBrief,
  requestId: RuntimeRequestId,
): TeamBriefDraft | null {
  if (draft === undefined) return null;
  if (draft.base.revisionId !== brief.revisionId) {
    return written(draft) ? draft : newTeamBriefDraft(brief, requestId, draft.editing);
  }
  // The same plan may be asked again, under a new request.
  return draft.requestId === requestId ? draft : { ...draft, requestId };
}

/**
 * The draft left once the user turns to the newer plan. Feedback is about what to change, so it
 * still applies; an edited copy of the old plan does not.
 */
export function seeNewTeamPlan(
  draft: TeamBriefDraft,
  brief: AgentTeamBrief,
  requestId: RuntimeRequestId,
): TeamBriefDraft | null {
  return draft.editing
    ? null
    : { ...newTeamBriefDraft(brief, requestId, false), feedback: draft.feedback };
}

/**
 * The brief to show in place of a pending question, or null to show the question. An answer on
 * its way keeps the card, though the brief no longer waits on the request.
 */
export function teamPlanBrief(input: {
  readonly supported: boolean;
  readonly brief: AgentTeamBrief | null;
  readonly requestId: RuntimeRequestId | null;
  readonly answer: TeamBriefAnswer | undefined;
}): AgentTeamBrief | null {
  const { answer, brief, requestId } = input;
  if (requestId === null) return null;
  if (answer?.pending === true && answer.requestId === requestId) return answer.brief;
  return input.supported && isTeamPlanRequest(brief, requestId) ? brief : null;
}

export function teamBriefAnswerInput(
  threadId: ThreadId,
  brief: AgentTeamBrief,
  decision: OrchestrationV2AnswerTeamBriefInput["decision"],
  draft: TeamBriefDraft | null,
): OrchestrationV2AnswerTeamBriefInput {
  const input = { threadId, revisionId: brief.revisionId, decision };
  if (decision === "request_changes") {
    return { ...input, feedback: draft?.feedback.trim() ?? "" };
  }
  // A plan the server already has needs no second copy.
  return draft?.editing === true && teamBriefChanged(draft.texts, brief)
    ? { ...input, brief: teamBriefEdit(draft.texts, brief) }
    : input;
}

/** Sends one answer or dismissal of a plan. A refusal keeps the draft and says why. */
export async function sendTeamBriefAnswer(input: {
  readonly threadKey: string;
  readonly requestId: RuntimeRequestId;
  readonly brief: AgentTeamBrief;
  readonly send: () => Promise<AtomCommandResult<unknown, unknown>>;
  readonly describeError: (error: unknown) => string;
}): Promise<void> {
  const { brief, requestId, threadKey } = input;
  const current = appAtomRegistry.get(teamBriefAnswersAtom)[threadKey];
  if (current?.pending === true && current.requestId === requestId) return;
  const answer = { requestId, brief, pending: true, error: null };
  setEntry(teamBriefAnswersAtom, threadKey, answer);
  const result = await input.send();
  if (result._tag === "Success") {
    setTeamBriefDraft(threadKey, null);
    return;
  }
  setEntry(
    teamBriefAnswersAtom,
    threadKey,
    isAtomCommandInterrupted(result)
      ? undefined
      : {
          ...answer,
          pending: false,
          error: input.describeError(squashAtomCommandFailure(result)),
        },
  );
}

// An answered plan's draft goes. A cancelled request may be the lead revising the plan, so its
// draft stays for the next question.
onThreadRequestsResolved(({ environmentId, threadId, pendingRequestIds, unansweredRequestIds }) => {
  const key = scopedThreadKey(environmentId, threadId);
  const draft = appAtomRegistry.get(teamBriefDraftsAtom)[key];
  if (
    draft !== undefined &&
    !pendingRequestIds.includes(draft.requestId) &&
    !unansweredRequestIds.includes(draft.requestId)
  ) {
    setTeamBriefDraft(key, null);
  }
  const answer = appAtomRegistry.get(teamBriefAnswersAtom)[key];
  if (answer !== undefined && !pendingRequestIds.includes(answer.requestId)) {
    setEntry(teamBriefAnswersAtom, key, undefined);
  }
});

/** A long plan is folded, as on desktop. */
export function isLongTeamPlan(markdown: string): boolean {
  return markdown.length > 900 || markdown.split("\n").length > 20;
}

/** The first ten lines of a long plan that say something. */
export function teamPlanPreview(markdown: string): string {
  const lines = markdown.split("\n");
  let seen = 0;
  for (const [index, line] of lines.entries()) {
    if (line.trim().length === 0) continue;
    if (seen === 10) return lines.slice(0, index).join("\n").trim();
    seen += 1;
  }
  return markdown;
}
