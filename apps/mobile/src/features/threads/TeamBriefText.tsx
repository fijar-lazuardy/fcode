import type { AgentTeamBrief, EnvironmentId, ThreadId } from "@t3tools/contracts";
import { markdownProseDirection } from "@t3tools/shared/textDirection";
import { useGT } from "gt-react-native";
import { useState, type ReactNode } from "react";
import { Pressable, View } from "react-native";

import { AppText as Text } from "../../components/ui/AppText";
import { isLongTeamPlan, teamPlanPreview } from "../../state/team-brief";
import { QuestionText } from "./PendingUserInputCard";

export function BriefHeading(props: { readonly children: ReactNode }) {
  return (
    <Text
      accessibilityRole="header"
      className="font-t3-bold text-xs uppercase tracking-[1px] text-foreground-muted"
    >
      {props.children}
    </Text>
  );
}

/** A team's brief to read, with a long plan folded. */
export function TeamBriefText(props: {
  readonly brief: AgentTeamBrief;
  readonly environmentId: EnvironmentId;
  readonly threadId: ThreadId;
  readonly workspaceRoot: string | null;
}) {
  const gt = useGT();
  const { brief } = props;
  const [openRevision, setOpenRevision] = useState<string | null>(null);
  const open = openRevision === brief.revisionId;
  const plan = brief.plan ?? "";
  const long = isLongTeamPlan(plan);
  return (
    <View className="gap-3">
      <View className="gap-1">
        <BriefHeading>{gt("Goal")}</BriefHeading>
        <Text selectable className="text-sm leading-5 text-foreground">
          {brief.goal}
        </Text>
      </View>
      <View className="gap-1">
        <BriefHeading>{gt("Done when")}</BriefHeading>
        {brief.doneWhen.map((check, index) => (
          // Checks may repeat, and a revision never changes its own.
          // oxlint-disable-next-line react/no-array-index-key
          <View key={index} className="flex-row gap-2">
            <Text
              accessibilityElementsHidden
              importantForAccessibility="no"
              className="text-sm leading-5 text-foreground-muted"
            >
              •
            </Text>
            <Text selectable className="min-w-0 flex-1 text-sm leading-5 text-foreground">
              {check}
            </Text>
          </View>
        ))}
      </View>
      {brief.limits ? (
        <View className="gap-1">
          <BriefHeading>{gt("Limits", { $context: "what a team must not do" })}</BriefHeading>
          <Text selectable className="text-sm leading-5 text-foreground">
            {brief.limits}
          </Text>
        </View>
      ) : null}
      {plan ? (
        <View className="gap-1">
          <View className="flex-row items-center justify-between gap-2">
            <BriefHeading>{gt("Plan", { $context: "noun, what a team will do" })}</BriefHeading>
            {long ? (
              <Pressable
                accessibilityRole="button"
                accessibilityState={{ expanded: open }}
                onPress={() => setOpenRevision(open ? null : brief.revisionId)}
                className="min-h-9 justify-center px-1 active:opacity-70"
              >
                <Text className="font-t3-medium text-sm text-primary-text">
                  {open ? gt("Show less") : gt("Show all")}
                </Text>
              </Pressable>
            ) : null}
          </View>
          <QuestionText
            markdown={long && !open ? teamPlanPreview(plan) : plan}
            environmentId={props.environmentId}
            threadId={props.threadId}
            workspaceRoot={props.workspaceRoot}
            setDirection={markdownProseDirection(plan)}
          />
        </View>
      ) : null}
    </View>
  );
}
