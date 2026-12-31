import { useAtomValue } from "@effect/atom-react";
import { supportsAgentTeams } from "@t3tools/client-runtime/state/agent-teams";
import type { RuntimeRequestId, ScopedThreadRef, ServerConfig } from "@t3tools/contracts";
import { Atom } from "effect/reactivity";

import { scopedThreadKey } from "../../lib/scopedEntities";
import { teamBriefAnswersAtom, teamPlanBrief } from "../../state/team-brief";
import { environmentThreadDetails } from "../../state/threads";

const NO_THREAD_ATOM = Atom.make(null).pipe(Atom.withLabel("mobile:team-plan:no-thread"));

/** The selected thread's own brief when its pending request asks to approve it. */
export function useTeamPlanBrief(input: {
  readonly threadRef: ScopedThreadRef | null;
  readonly serverConfig: ServerConfig | null | undefined;
  readonly requestId: RuntimeRequestId | null;
}) {
  const { threadRef } = input;
  const brief = useAtomValue(
    threadRef === null ? NO_THREAD_ATOM : environmentThreadDetails.quietThreadAtom(threadRef),
    (thread) => thread?.projection.thread.teamBrief ?? null,
  );
  const answer =
    useAtomValue(teamBriefAnswersAtom)[
      threadRef === null ? "" : scopedThreadKey(threadRef.environmentId, threadRef.threadId)
    ];
  return teamPlanBrief({
    supported: supportsAgentTeams(input.serverConfig),
    brief,
    requestId: input.requestId,
    answer,
  });
}
