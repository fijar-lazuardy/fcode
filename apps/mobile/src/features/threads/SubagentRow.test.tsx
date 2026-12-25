import type { OrchestrationV2Subagent } from "@t3tools/contracts";
import type { ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, vi } from "vite-plus/test";

const harness = vi.hoisted(() => ({ child: null as unknown }));

type Children = { children?: ReactNode };

vi.mock("react-native", () => ({
  View: ({ children }: Children) => <div>{children}</div>,
}));
vi.mock("../../components/ui/AppText", () => ({
  AppText: ({ children }: Children) => <span>{children}</span>,
}));
vi.mock("../../components/ui/AppSymbol", () => ({ SymbolView: () => null }));
vi.mock("../../components/ProviderIcon", () => ({
  ProviderIcon: () => null,
  ProviderInstanceIcon: () => null,
}));
vi.mock("./SubagentStatusDot", () => ({
  SubagentStatusDot: () => null,
  SUBAGENT_TONE_TEXT_CLASS: {},
}));
vi.mock("../../lib/cn", () => ({ cn: () => "" }));
vi.mock("../../state/entities", () => ({
  useEnvironmentServerConfig: () => null,
  useProject: () => null,
  useThreadShell: (ref: { threadId: string } | null) =>
    ref?.threadId === "child" && harness.child !== null ? { source: harness.child } : null,
}));

import { SubagentRow } from "./SubagentRow";

const subagent = {
  threadId: "lead",
  childThreadId: "child",
  model: "task-model",
  driver: "codex",
  providerInstanceId: "codex",
  title: "Check it",
  prompt: "Check it",
  status: "completed",
  result: null,
} as unknown as OrchestrationV2Subagent;

function render(team: Parameters<typeof SubagentRow>[0]["team"], status = "completed") {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const container = document.createElement("div");
  const root = createRoot(container);
  act(() =>
    root.render(
      <SubagentRow
        environmentId={"env" as never}
        subagent={{ ...subagent, status: status as "completed" }}
        elapsed={null}
        team={team}
      />,
    ),
  );
  const text = container.textContent ?? "";
  act(() => root.unmount());
  return text;
}

const team = {
  role: "review",
  modelSelection: { model: "newest-model" } as never,
  verdict: undefined,
  verdictTaskId: undefined,
};

it("says the role and the child's own model, else its task's", () => {
  harness.child = null;
  expect(render(team)).toContain("Review · newest-model");
  harness.child = { modelSelection: { model: "own-model" } };
  expect(render(team)).toContain("Review · own-model");
  expect(render(undefined)).toContain("task-model");
  expect(render(undefined)).not.toContain("Review ·");
});

it("leaves the verdict to say that a judged review is done", () => {
  const verdict = { outcome: "pass", checks: [], findings: [], briefRevisionId: "r" };
  expect(render(team)).toContain("Completed");
  expect(render({ ...team, verdict })).not.toContain("Completed");
  expect(render({ ...team, verdict }, "running")).toContain("Working");
});
