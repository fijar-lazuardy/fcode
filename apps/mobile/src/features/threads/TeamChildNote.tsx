import { scopeThreadRef } from "@t3tools/client-runtime/environment";
import { teamRoleName } from "@t3tools/client-runtime/state/agent-teams";
import { resolveSubagentMetadata } from "@t3tools/client-runtime/state/subagent-display";
import type { EnvironmentId, ModelSelection, ServerConfig, ThreadId } from "@t3tools/contracts";
import { useGT, useMessages } from "gt-react-native";
import { useState } from "react";
import { View } from "react-native";

import { AppText as Text } from "../../components/ui/AppText";
import { SymbolView } from "../../components/ui/AppSymbol";
import { loadedTeamChild } from "../../state/team-progress";

/** On a team's worker thread: its role and model, and whether it may change files. */
export function TeamChildNote(props: {
  readonly environmentId: EnvironmentId;
  readonly parentThreadId: ThreadId;
  readonly threadId: ThreadId;
  readonly modelSelection: ModelSelection;
  readonly readOnly: boolean;
  readonly serverConfig: ServerConfig | null | undefined;
  /** Hidden while something else has the room; staying mounted keeps the role. */
  readonly covered: boolean;
}) {
  const gt = useGT();
  const messages = useMessages();
  const [child] = useState(() =>
    loadedTeamChild(scopeThreadRef(props.environmentId, props.parentThreadId), props.threadId),
  );
  if (props.covered || child === null) return null;
  const provider = props.serverConfig?.providers.find(
    (candidate) => candidate.instanceId === props.modelSelection.instanceId,
  );
  const { modelLabel } = resolveSubagentMetadata(
    { model: null, modelSelection: props.modelSelection, provider },
    messages,
  );
  return (
    <View className="flex-row items-center gap-2 px-5 pb-2">
      <SymbolView name="person.2" size={13} tintColorClassName="accent-icon-muted" />
      <Text className="min-w-0 flex-1 text-xs text-foreground-muted">
        {child ? `${teamRoleName(child.role, messages)} · ` : ""}
        {modelLabel}
        {props.readOnly ? ` · ${gt("Can't change files.")}` : ""}
      </Text>
    </View>
  );
}
