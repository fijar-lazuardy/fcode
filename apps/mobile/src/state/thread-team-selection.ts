import { errorDisplayMessage } from "@t3tools/client-runtime/errors";
import { runAtomCommand, squashAtomCommandFailure } from "@t3tools/client-runtime/state/runtime";
import type { AgentTeamEntry } from "@t3tools/client-runtime/state/agent-teams";
import type { AgentTeamId, EnvironmentId, ModelSelection, ThreadId } from "@t3tools/contracts";
import { msg } from "gt-react-native";

import * as Dialog from "../components/ui/Dialog";
import { m } from "../i18n/messages";
import { scopedThreadKey } from "../lib/scopedEntities";
import { appAtomRegistry } from "./atom-registry";
import { modelSelectionsEqual } from "./thread-outbox-model";
import { threadEnvironment } from "./threads";
import {
  releaseComposerDraftModelSelection,
  updateComposerDraftSettings,
} from "./use-composer-drafts";

/**
 * Has a thread lead `team`, or none. A team also moves the thread to its lead model, on any
 * provider, as the desktop does; the server hands the thread over or says why it can't.
 */
export async function selectThreadTeam(input: {
  readonly environmentId: EnvironmentId;
  readonly threadId: ThreadId;
  readonly currentTeamId: AgentTeamId | null | undefined;
  readonly currentModel: ModelSelection;
  readonly team: AgentTeamEntry | null;
}): Promise<void> {
  const { environmentId, threadId, team } = input;
  if ((team?.id ?? null) === (input.currentTeamId ?? null)) return;
  const changed = await runAtomCommand(
    appAtomRegistry,
    threadEnvironment.updateMetadata,
    { environmentId, input: { threadId, agentTeamId: team?.id ?? null } },
    { label: "change team", reportFailure: false },
  );
  if (changed._tag === "Failure") {
    Dialog.alert(
      m(msg("Team not changed")),
      errorDisplayMessage(squashAtomCommandFailure(changed), m) ?? m(msg("Try again.")),
    );
    return;
  }
  if (team === null || modelSelectionsEqual(input.currentModel, team.team.lead)) return;
  const threadKey = scopedThreadKey(environmentId, threadId);
  // Its own object, so an older reply for an equal pick cannot release this one.
  const modelSelection = { ...team.team.lead };
  updateComposerDraftSettings(threadKey, { modelSelection });
  const result = await runAtomCommand(
    appAtomRegistry,
    threadEnvironment.setModelSelection,
    { environmentId, input: { threadId, modelSelection } },
    { label: "change model", reportFailure: false },
  );
  // Released either way: on failure the thread keeps the model it runs on.
  releaseComposerDraftModelSelection(threadKey, modelSelection);
  if (result._tag === "Failure") {
    Dialog.alert(
      m(msg("Model not changed")),
      m(
        msg("The team was changed, but the thread keeps its model. {detail}", {
          detail: errorDisplayMessage(squashAtomCommandFailure(result), m) ?? m(msg("Try again.")),
        }),
      ),
    );
  }
}
