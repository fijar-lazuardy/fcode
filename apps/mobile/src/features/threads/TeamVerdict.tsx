import { teamCheckStatusText, teamVerdictText } from "@t3tools/client-runtime/state/agent-teams";
import type { AgentTeamReviewVerdict } from "@t3tools/contracts";
import { T, useGT, useMessages } from "gt-react-native";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { AppText as Text } from "../../components/ui/AppText";
import { SymbolView, type AppSymbolName } from "../../components/ui/AppSymbol";

// The marks differ in shape, so a verdict reads without colour.
const LOOKS: Readonly<Record<string, { readonly icon: AppSymbolName; readonly tint: string }>> = {
  pass: { icon: "checkmark", tint: "accent-adaptive-emerald-600-400" },
  fail: { icon: "xmark", tint: "accent-adaptive-rose-600-400" },
  not_verified: { icon: "exclamationmark.triangle", tint: "accent-adaptive-amber-600-400" },
  missing: { icon: "exclamationmark.circle", tint: "accent-adaptive-amber-600-400" },
};
const UNKNOWN_LOOK = { icon: "circle", tint: "accent-icon-muted" } as const;

/** A finished review's verdict, which opens what it checked and found. */
export function TeamVerdict(props: {
  readonly title: string;
  readonly verdict: AgentTeamReviewVerdict;
}) {
  const gt = useGT();
  const messages = useMessages();
  const [open, setOpen] = useState(false);
  const word = teamVerdictText(props.verdict.outcome, messages);
  if (word === null) return null;
  const look = LOOKS[props.verdict.outcome] ?? UNKNOWN_LOOK;
  const { checks, findings } = props.verdict;
  return (
    <View className="gap-2">
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={gt("Verdict of {title}: {verdict}", {
          title: props.title,
          verdict: word,
        })}
        accessibilityState={{ expanded: open }}
        onPress={() => setOpen(!open)}
        className="min-h-10 flex-row items-center gap-2 self-start rounded-full border border-border px-3 active:bg-subtle"
      >
        <SymbolView name={look.icon} size={13} tintColorClassName={look.tint} />
        <Text className="font-t3-medium text-xs text-foreground">{word}</Text>
        <SymbolView
          name={open ? "chevron.up" : "chevron.down"}
          size={11}
          tintColorClassName="accent-icon-subtle"
        />
      </Pressable>
      {open ? (
        <View className="gap-3 rounded-xl border border-border p-3">
          {checks.length === 0 && findings.length === 0 ? (
            <Text selectable className="text-xs text-foreground-muted">
              <T>The reviewer gave no checks or findings.</T>
            </Text>
          ) : null}
          {checks.map((check, index) => {
            // "missing" is an outcome, not a check's status.
            const status =
              (check.status === "missing" ? undefined : LOOKS[check.status]) ?? UNKNOWN_LOOK;
            return (
              // oxlint-disable-next-line react/no-array-index-key -- a verdict never changes, and two checks may read the same
              <View key={index} className="flex-row gap-2">
                <View className="h-5 justify-center">
                  <SymbolView name={status.icon} size={13} tintColorClassName={status.tint} />
                </View>
                <View className="min-w-0 flex-1 gap-0.5">
                  <Text selectable className="text-sm text-foreground">
                    {check.check}
                  </Text>
                  <Text className="font-t3-medium text-xs text-foreground">
                    {teamCheckStatusText(check.status, messages)}
                  </Text>
                  {check.reason ? (
                    <Text selectable className="text-xs text-foreground-muted">
                      {check.reason}
                    </Text>
                  ) : null}
                </View>
              </View>
            );
          })}
          {findings.length > 0 ? (
            <View className="gap-1">
              <Text className="font-t3-medium text-xs text-foreground-muted">
                <T>Findings</T>
              </Text>
              {findings.map((finding, index) => (
                // oxlint-disable-next-line react/no-array-index-key -- a verdict never changes, and two findings may read the same
                <Text key={index} selectable className="text-sm text-foreground">
                  • {finding}
                </Text>
              ))}
            </View>
          ) : null}
        </View>
      ) : null}
    </View>
  );
}
