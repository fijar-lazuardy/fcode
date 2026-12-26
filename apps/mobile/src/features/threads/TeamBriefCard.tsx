import { useAtomValue } from "@effect/atom-react";
import { errorDisplayMessage } from "@t3tools/client-runtime/errors";
import {
  teamBriefChanged,
  teamBriefProblem,
  type TeamBriefTexts,
} from "@t3tools/client-runtime/state/agent-teams";
import type {
  AgentTeamBrief,
  EnvironmentId,
  OrchestrationV2AnswerTeamBriefInput,
  ThreadId,
} from "@t3tools/contracts";
import { T, useGT, useMessages } from "gt-react-native";
import { useEffect, useEffectEvent, useRef } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";

import { AppText as Text, AppTextInput as TextInput } from "../../components/ui/AppText";
import { Button } from "../../components/ui/Button";
import { m } from "../../i18n/messages";
import { scopedThreadKey } from "../../lib/scopedEntities";
import type { PendingUserInput } from "../../lib/threadActivity";
import { appAtomRegistry } from "../../state/atom-registry";
import { orchestrationEnvironment } from "../../state/orchestration";
import {
  clearTeamBriefError,
  currentTeamBriefDraft,
  newTeamBriefDraft,
  seeNewTeamPlan,
  sendTeamBriefAnswer,
  setTeamBriefDraft,
  teamBriefAnswerInput,
  teamBriefAnswersAtom,
  teamBriefDraftsAtom,
  type TeamBriefDraft,
} from "../../state/team-brief";
import { threadEnvironment } from "../../state/threads";
import { useAtomCommand } from "../../state/use-atom-command";
import { CollapsibleRequestCard, type CollapsibleRequestCardProps } from "./CollapsibleRequestCard";
import { BriefHeading, TeamBriefText } from "./TeamBriefText";

export interface TeamBriefCardProps extends CollapsibleRequestCardProps {
  readonly environmentId: EnvironmentId;
  readonly threadId: ThreadId;
  readonly workspaceRoot: string | null;
  readonly request: PendingUserInput;
  readonly brief: AgentTeamBrief;
  readonly connected: boolean;
  readonly onInputFocusChange?: (focused: boolean) => void;
}

function BriefField(props: {
  readonly label: string;
  readonly value: string;
  readonly editable: boolean;
  readonly placeholder?: string;
  readonly autoFocus?: boolean;
  readonly className?: string;
  readonly onChangeText: (text: string) => void;
  readonly onInputFocusChange: ((focused: boolean) => void) | undefined;
}) {
  const focused = useRef(false);
  const setFocused = (value: boolean) => {
    focused.current = value;
    props.onInputFocusChange?.(value);
  };
  // Unmounted inputs never emit onBlur; explicitly release keyboard ownership.
  const releaseFocus = useEffectEvent(() => {
    if (focused.current) props.onInputFocusChange?.(false);
  });
  // oxlint-disable-next-line t3code/no-unreasoned-state-sync -- releases keyboard ownership on unmount, since an unmounted native input never emits blur
  useEffect(() => () => releaseFocus(), []);
  return (
    // Uncontrolled, so Fabric does not rebuild the native text on every keystroke.
    <TextInput
      accessibilityLabel={props.label}
      defaultValue={props.value}
      multiline
      editable={props.editable}
      autoFocus={props.autoFocus}
      placeholder={props.placeholder}
      textAlignVertical="top"
      className={props.className}
      onChangeText={props.onChangeText}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
    />
  );
}

/** Stands in for the question that asks the user to approve a team's plan. */
export function TeamBriefCard(props: TeamBriefCardProps) {
  const gt = useGT();
  const messages = useMessages();
  const { brief, environmentId, request, threadId } = props;
  const { requestId } = request;
  const threadKey = scopedThreadKey(environmentId, threadId);
  const stored = useAtomValue(teamBriefDraftsAtom)[threadKey];
  const answer = useAtomValue(teamBriefAnswersAtom)[threadKey];
  const draft = currentTeamBriefDraft(stored, brief, requestId);
  const permitted = useAtomValue(
    orchestrationEnvironment.answerTeamBrief.permissionAtom(environmentId),
  );
  const answerBrief = useAtomCommand(orchestrationEnvironment.answerTeamBrief, {
    reportFailure: false,
  });
  const dismiss = useAtomCommand(threadEnvironment.dismissUserInput, { reportFailure: false });
  const window = useWindowDimensions();
  // Large text or a short window leaves a pinned footer no room, so the actions lead instead.
  const actionsLead = window.fontScale >= 1.5 || window.height < 500;

  const current = answer?.requestId === requestId ? answer : null;
  const busy = current?.pending === true;
  const blocked =
    !permitted || !props.canOperateThread
      ? gt("This connection cannot submit answers.")
      : !props.connected
        ? gt("Reconnect to the environment to answer.")
        : null;
  const disabled = busy || blocked !== null;
  const outdated = !busy && draft !== null && draft.base.revisionId !== brief.revisionId;
  const changed = draft?.editing === true && teamBriefChanged(draft.texts, brief);
  const problem = draft && changed ? teamBriefProblem(draft.texts, brief, messages) : null;

  // Read at call time: two fields can change before a render.
  const patchDraft = (patch: (draft: TeamBriefDraft) => TeamBriefDraft) => {
    const latest = currentTeamBriefDraft(
      appAtomRegistry.get(teamBriefDraftsAtom)[threadKey],
      brief,
      requestId,
    );
    if (latest) setTeamBriefDraft(threadKey, patch(latest));
  };
  const setText = (field: keyof TeamBriefTexts) => (text: string) =>
    patchDraft((latest) => ({ ...latest, texts: { ...latest.texts, [field]: text } }));
  const startDraft = (editing: boolean) =>
    setTeamBriefDraft(threadKey, newTeamBriefDraft(brief, requestId, editing));
  const dropDraft = () => {
    setTeamBriefDraft(threadKey, null);
    clearTeamBriefError(threadKey);
  };
  const send = (run: Parameters<typeof sendTeamBriefAnswer>[0]["send"]) =>
    void sendTeamBriefAnswer({
      threadKey,
      requestId,
      brief,
      send: run,
      describeError: (error) => errorDisplayMessage(error, m) ?? String(error),
    });
  const decide = (decision: OrchestrationV2AnswerTeamBriefInput["decision"]) =>
    send(() =>
      answerBrief({
        environmentId,
        input: teamBriefAnswerInput(threadId, brief, decision, draft),
      }),
    );

  const field = (name: keyof TeamBriefTexts, heading: string, label: string) =>
    draft ? (
      <View className="gap-1">
        <BriefHeading>{heading}</BriefHeading>
        <BriefField
          key={draft.base.revisionId}
          label={label}
          value={draft.texts[name]}
          editable={!busy}
          onChangeText={setText(name)}
          onInputFocusChange={props.onInputFocusChange}
        />
      </View>
    ) : null;

  const actions = (
    <View className="gap-2">
      {outdated && draft ? (
        <View className="gap-2">
          <Text accessibilityRole="alert" className="text-sm text-warning-foreground">
            <T>The lead changed the plan while you were writing.</T>
          </Text>
          <View className="flex-row flex-wrap gap-2">
            <Button
              size="compact"
              label={gt("See the new plan")}
              onPress={() => {
                setTeamBriefDraft(threadKey, seeNewTeamPlan(draft, brief, requestId));
                clearTeamBriefError(threadKey);
              }}
            />
            {draft.editing ? (
              <Button
                size="compact"
                label={gt("Keep my version")}
                onPress={() => patchDraft((latest) => ({ ...latest, base: brief, requestId }))}
              />
            ) : null}
          </View>
        </View>
      ) : null}
      {draft && !draft.editing ? (
        <BriefField
          key="feedback"
          label={gt("What to change")}
          placeholder={gt("What should the lead change?")}
          value={draft.feedback}
          editable={!busy}
          autoFocus
          className="max-h-32"
          onChangeText={(feedback) => patchDraft((latest) => ({ ...latest, feedback }))}
          onInputFocusChange={props.onInputFocusChange}
        />
      ) : null}
      {problem !== null ? (
        <Text accessibilityRole="alert" className="text-sm text-danger-foreground">
          {problem}
        </Text>
      ) : null}
      {current?.error ? (
        <Text
          accessibilityRole="alert"
          accessibilityLiveRegion="polite"
          className="text-sm text-danger-foreground"
        >
          {gt("Not answered: {reason}", { reason: current.error })}
        </Text>
      ) : null}
      {draft === null ? (
        <>
          <Button
            label={gt("Approve plan")}
            tone="primary"
            fullWidth
            loading={busy}
            disabled={disabled}
            onPress={() => decide("approve")}
          />
          <View className="flex-row flex-wrap gap-2">
            <Button
              size="compact"
              label={gt("Request changes")}
              disabled={disabled}
              onPress={() => startDraft(false)}
            />
            <Button
              size="compact"
              label={gt("Edit", { $context: "verb, edits a team's plan" })}
              disabled={disabled}
              onPress={() => startDraft(true)}
            />
          </View>
        </>
      ) : draft.editing ? (
        <View className="flex-row flex-wrap gap-2">
          <Button
            size="compact"
            label={gt("Approve my version")}
            tone="primary"
            loading={busy}
            disabled={disabled || outdated || problem !== null}
            onPress={() => decide("approve")}
          />
          <Button size="compact" label={gt("Discard edits")} disabled={busy} onPress={dropDraft} />
        </View>
      ) : (
        <View className="flex-row flex-wrap gap-2">
          <Button
            size="compact"
            label={gt("Send")}
            tone="primary"
            loading={busy}
            disabled={disabled || outdated || draft.feedback.trim().length === 0}
            onPress={() => decide("request_changes")}
          />
          <Button size="compact" label={gt("Cancel")} disabled={busy} onPress={dropDraft} />
        </View>
      )}
      {request.dismissible ? (
        <Button
          label={gt("Dismiss")}
          tone="text"
          disabled={disabled}
          onPress={() => send(() => dismiss({ environmentId, input: { threadId, requestId } }))}
        />
      ) : null}
      {blocked !== null ? (
        <Text className="text-xs text-foreground-tertiary">{blocked}</Text>
      ) : null}
    </View>
  );

  const eyebrow = (
    <Text className="font-t3-bold text-2xs uppercase tracking-[1.1px] text-foreground-secondary">
      <T>Plan approval</T>
    </Text>
  );
  return (
    <CollapsibleRequestCard
      canOperateThread={props.canOperateThread}
      maxHeight={props.maxHeight}
      collapsed={props.collapsed}
      onToggleCollapsed={props.onToggleCollapsed}
      onStopThread={props.onStopThread}
      cardProgress={props.cardProgress}
      cardCoverage={props.cardCoverage}
      onLayout={props.onLayout}
      expandLabel={gt("Expand plan approval")}
      collapseLabel={gt("Collapse plan approval")}
      barContent={eyebrow}
      headerContent={
        <>
          {eyebrow}
          <Text className="font-t3-bold text-lg text-foreground">
            <T>Approve this plan?</T>
          </Text>
        </>
      }
    >
      <ScrollView
        bounces={false}
        className="min-h-0"
        contentContainerClassName="gap-3 pb-1"
        keyboardShouldPersistTaps="handled"
        nestedScrollEnabled
        showsVerticalScrollIndicator
        style={{ flexShrink: 1 }}
      >
        {actionsLead ? actions : null}
        {draft?.editing ? (
          <>
            {field("goal", gt("Goal"), gt("Edit goal"))}
            {field("checks", gt("Done when (one check a line)"), gt("Edit checks"))}
            {field(
              "limits",
              gt("Limits", { $context: "what a team must not do" }),
              gt("Edit limits"),
            )}
            {field("plan", gt("Plan", { $context: "noun, what a team will do" }), gt("Edit plan"))}
          </>
        ) : (
          <TeamBriefText
            brief={brief}
            environmentId={environmentId}
            threadId={threadId}
            workspaceRoot={props.workspaceRoot}
          />
        )}
      </ScrollView>
      {actionsLead ? null : actions}
    </CollapsibleRequestCard>
  );
}
