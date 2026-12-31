import { useAtomValue } from "@effect/atom-react";
import { useIsFocused } from "@react-navigation/native";
import { errorDisplayMessage } from "@t3tools/client-runtime/errors";
import {
  teamRoleName,
  teamRoundsText,
  teamStepStateText,
} from "@t3tools/client-runtime/state/agent-teams";
import type { EnvironmentId, OrchestrationV2TeamProgress, ThreadId } from "@t3tools/contracts";
import * as Option from "effect/Option";
import { AsyncResult, Atom } from "effect/reactivity";
import { T, useGT, useMessages, Var } from "gt-react-native";
import { useState } from "react";
import { Pressable, ScrollView, useWindowDimensions, View } from "react-native";

import { AppText as Text } from "../../components/ui/AppText";
import { SymbolView, type AppSymbolName } from "../../components/ui/AppSymbol";
import { Button } from "../../components/ui/Button";
import { m } from "../../i18n/messages";
import { scopedThreadKey } from "../../lib/scopedEntities";
import { orchestrationEnvironment } from "../../state/orchestration";
import {
  isTeamStepChanging,
  sendTeamStepSkip,
  teamProgressAtom,
  teamStepChangesAtom,
} from "../../state/team-progress";
import { useAtomCommand } from "../../state/use-atom-command";

type Step = OrchestrationV2TeamProgress["steps"][number];

// The marks differ in shape, so a step reads without colour.
const STEP_ICONS: Readonly<Record<string, AppSymbolName>> = {
  todo: "circle",
  running: "circle.inset.filled",
  done: "checkmark.circle",
  skipped: "minus",
};

const NO_PROGRESS = Atom.make(AsyncResult.success(null)).pipe(
  Atom.withLabel("mobile:team-progress:none"),
);

interface TeamProgressStripProps {
  readonly environmentId: EnvironmentId;
  readonly threadId: ThreadId;
  /** The keyboard or something that waits for the user has the room. */
  readonly covered: boolean;
  readonly canOperateThread: boolean;
  readonly connected: boolean;
}

/** Where a team's steps stand, and that a lead out of fix rounds waits for the user. */
export function TeamProgressStrip(props: TeamProgressStripProps) {
  const { environmentId, threadId } = props;
  const gt = useGT();
  const messages = useMessages();
  const focused = useIsFocused();
  const windowHeight = useWindowDimensions().height;
  const result = useAtomValue(focused ? teamProgressAtom(environmentId, threadId) : NO_PROGRESS);
  const answer = Option.getOrNull(AsyncResult.value(result));
  // A screen under another keeps what it showed and asks nothing.
  const [shown, setShown] = useState(answer);
  if (focused && shown !== answer) setShown(answer);
  const progress = focused ? answer : shown;
  const changes = useAtomValue(teamStepChangesAtom(scopedThreadKey(environmentId, threadId)));
  const permitted = useAtomValue(
    orchestrationEnvironment.setTeamStepSkipped.permissionAtom(environmentId),
  );
  const setSkipped = useAtomCommand(orchestrationEnvironment.setTeamStepSkipped, {
    reportFailure: false,
  });
  const [expanded, setExpanded] = useState(false);

  if (props.covered || progress === null) return null;
  const { steps, rounds } = progress;
  const waiting = rounds?.waiting === true ? teamRoundsText(rounds.limit, messages) : null;
  if (steps.length === 0 && waiting === null) return null;

  const current =
    steps.find((step) => step.state === "running") ??
    steps.find((step) => step.state !== "done" && step.state !== "skipped") ??
    steps.at(-1);
  const change = (step: Step, skipped: boolean) =>
    void sendTeamStepSkip({
      environmentId,
      threadId,
      step: step.step,
      skipped,
      progress,
      send: () => setSkipped({ environmentId, input: { threadId, step: step.step, skipped } }),
      describeError: (error) => errorDisplayMessage(error, m) ?? String(error),
    });

  return (
    <View className="px-4 pb-2">
      <View className="rounded-2xl border border-border bg-card px-3">
        {current === undefined ? null : (
          <Pressable
            accessibilityRole="button"
            accessibilityState={{ expanded }}
            accessibilityLabel={gt("Team steps, {step}: {state}", {
              step: teamRoleName(current.step, messages),
              state: teamStepStateText(current.state, messages),
            })}
            onPress={() => setExpanded(!expanded)}
            className="min-h-10 flex-row items-center gap-2"
          >
            <SymbolView
              name={STEP_ICONS[current.state] ?? "circle"}
              size={14}
              tintColorClassName="accent-icon-muted"
            />
            <Text numberOfLines={1} className="min-w-0 flex-1 text-xs text-foreground">
              <T>
                Team steps · <Var>{teamRoleName(current.step, messages)}</Var>:{" "}
                <Var>{teamStepStateText(current.state, messages)}</Var>
              </T>
            </Text>
            <Text className="text-xs tabular-nums text-foreground-muted">
              {steps.filter((step) => step.state === "done" || step.state === "skipped").length}/
              {steps.length}
            </Text>
            <SymbolView
              name={expanded ? "chevron.down" : "chevron.up"}
              size={11}
              tintColorClassName="accent-icon-subtle"
            />
          </Pressable>
        )}
        {expanded && steps.length > 0 ? (
          <ScrollView nestedScrollEnabled style={{ maxHeight: windowHeight * 0.3 }}>
            {steps.map((step) => {
              const name = teamRoleName(step.step, messages);
              const changing = isTeamStepChanging(changes.steps[step.step], step, progress);
              const action = step.canSkip ? true : step.canUndo ? false : null;
              return (
                <View key={step.step} className="min-h-12 flex-row items-center gap-2">
                  <SymbolView
                    name={STEP_ICONS[step.state] ?? "circle"}
                    size={14}
                    tintColorClassName="accent-icon-muted"
                  />
                  <View className="min-w-0 flex-1">
                    <Text numberOfLines={1} className="text-sm text-foreground">
                      {name}
                    </Text>
                    <Text className="text-xs text-foreground-muted">
                      {changing ? gt("changing…") : teamStepStateText(step.state, messages)}
                    </Text>
                  </View>
                  {action === null ? null : (
                    <Button
                      size="compact"
                      tone="text"
                      label={action ? gt("Skip this step") : gt("Undo skip")}
                      accessibilityLabel={
                        action
                          ? gt("Skip this step: {step}", { step: name })
                          : gt("Undo skip: {step}", { step: name })
                      }
                      disabled={
                        changing || !props.connected || !permitted || !props.canOperateThread
                      }
                      onPress={() => change(step, action)}
                    />
                  )}
                </View>
              );
            })}
          </ScrollView>
        ) : null}
        {waiting === null ? null : (
          <View accessibilityLiveRegion="polite" className="flex-row gap-2 py-2">
            <SymbolView
              name="exclamationmark.circle"
              size={14}
              tintColorClassName="accent-adaptive-amber-600-400"
            />
            <Text className="min-w-0 flex-1 text-xs text-foreground">{waiting}</Text>
          </View>
        )}
        {changes.refusal === null ? null : (
          <Text accessibilityLiveRegion="polite" className="py-2 text-xs text-danger-foreground">
            {changes.refusal.skipped
              ? gt("Not skipped: {reason}", { reason: changes.refusal.reason })
              : gt("Skip not undone: {reason}", { reason: changes.refusal.reason })}
          </Text>
        )}
      </View>
    </View>
  );
}
