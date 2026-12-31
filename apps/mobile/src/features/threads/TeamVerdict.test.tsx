import type { AgentTeamReviewVerdict } from "@t3tools/contracts";
import type { ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, vi } from "vite-plus/test";

type Children = { children?: ReactNode };

vi.mock("react-native", () => ({
  View: ({ children }: Children) => <div>{children}</div>,
  Pressable: (props: Children & { accessibilityLabel: string; onPress: () => void }) => (
    <button type="button" aria-label={props.accessibilityLabel} onClick={props.onPress}>
      {props.children}
    </button>
  ),
}));
vi.mock("../../components/ui/AppText", () => ({
  AppText: ({ children }: Children) => <span>{children}</span>,
}));
vi.mock("../../components/ui/AppSymbol", () => ({
  SymbolView: (props: { name: string }) => <i data-icon={props.name} />,
}));

import { TeamVerdict } from "./TeamVerdict";

async function open(verdict: Omit<AgentTeamReviewVerdict, "briefRevisionId">) {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const container = document.createElement("div");
  const root = createRoot(container);
  act(() =>
    root.render(<TeamVerdict title="Check it" verdict={{ ...verdict, briefRevisionId: "r" }} />),
  );
  const closed = container.textContent;
  const button = container.querySelector("button");
  const label = button?.getAttribute("aria-label");
  const icon = button?.querySelector("[data-icon]")?.getAttribute("data-icon");
  if (button) await act(async () => button.click());
  const text = container.textContent ?? "";
  act(() => root.unmount());
  return { closed, label, icon, text };
}

it.each([
  ["pass", "Pass", "checkmark"],
  ["fail", "Fail", "xmark"],
  ["not_verified", "Not verified", "exclamationmark.triangle"],
  ["missing", "No verdict", "exclamationmark.circle"],
])("names a %s verdict, with and without its checks", async (outcome, word, icon) => {
  const empty = await open({ outcome, checks: [], findings: [] });
  expect(empty).toMatchObject({ closed: word, label: `Verdict of Check it: ${word}`, icon });
  expect(empty.text).toContain("The reviewer gave no checks or findings.");

  const full = await open({
    outcome,
    checks: [
      { check: "Tests pass", status: "fail", reason: "Two are red" },
      { check: "Docs", status: "not_verified", reason: "" },
      { check: "Lint", status: "waived", reason: "" },
    ],
    findings: ["A leak"],
  });
  expect(full.closed).toBe(word);
  for (const text of [
    "Tests passFailTwo are red",
    "DocsNot verified",
    "Lintwaived",
    "Findings• A leak",
  ]) {
    expect(full.text).toContain(text);
  }
});

it("shows nothing for an outcome this build does not know", async () => {
  expect((await open({ outcome: "later", checks: [], findings: [] })).closed).toBe("");
});
