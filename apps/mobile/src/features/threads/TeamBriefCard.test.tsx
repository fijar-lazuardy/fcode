import { RegistryContext } from "@effect/atom-react";
import type { AgentTeamBrief, EnvironmentId, RuntimeRequestId, ThreadId } from "@t3tools/contracts";
import * as Cause from "effect/Cause";
import { AsyncResult, Atom } from "effect/reactivity";
import type { ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, expect, it, vi } from "vite-plus/test";

import type { PendingUserInput } from "../../lib/threadActivity";

const harness = vi.hoisted(() => ({
  calls: [] as Array<[string, unknown]>,
  refusal: null as string | null,
  permission: null as unknown,
}));

type Children = { children?: ReactNode };

vi.mock("react-native", () => ({
  View: ({ children }: Children) => <div>{children}</div>,
  ScrollView: ({ children }: Children) => <div>{children}</div>,
  useWindowDimensions: () => ({ fontScale: 1, height: 900 }),
}));
vi.mock("../../components/ui/AppText", () => ({
  AppText: ({ children }: Children) => <span>{children}</span>,
  AppTextInput: (props: {
    accessibilityLabel: string;
    defaultValue: string;
    editable: boolean;
    onChangeText: (text: string) => void;
  }) => (
    <textarea
      aria-label={props.accessibilityLabel}
      defaultValue={props.defaultValue}
      disabled={!props.editable}
      // The test types through this, as the native input reports text.
      onInput={(event) => props.onChangeText(event.currentTarget.value)}
    />
  ),
}));
vi.mock("../../components/ui/Button", () => ({
  Button: (props: { label: string; disabled?: boolean; onPress: () => void }) => (
    <button type="button" disabled={props.disabled} onClick={props.onPress}>
      {props.label}
    </button>
  ),
}));
vi.mock("./CollapsibleRequestCard", () => ({
  CollapsibleRequestCard: (props: { headerContent: ReactNode; children: ReactNode }) => (
    <div>
      {props.headerContent}
      {props.children}
    </div>
  ),
}));
vi.mock("./TeamBriefText", () => ({
  BriefHeading: ({ children }: Children) => <h2>{children}</h2>,
  TeamBriefText: (props: { brief: AgentTeamBrief }) => <p>{props.brief.goal}</p>,
}));
vi.mock("../../state/orchestration", () => ({
  orchestrationEnvironment: {
    answerTeamBrief: { name: "answer", permissionAtom: () => harness.permission },
  },
}));
vi.mock("../../state/threads", () => ({
  threadEnvironment: { dismissUserInput: { name: "dismiss" } },
}));
vi.mock("../../state/use-atom-command", () => ({
  useAtomCommand: (command: { name: string }) => async (value: { input: unknown }) => {
    harness.calls.push([command.name, value.input]);
    return harness.refusal === null
      ? AsyncResult.success(null)
      : AsyncResult.failure(Cause.fail(new Error(harness.refusal)));
  },
}));

import { appAtomRegistry } from "../../state/atom-registry";
import { teamBriefAnswersAtom, teamBriefDraftsAtom } from "../../state/team-brief";
import { TeamBriefCard } from "./TeamBriefCard";

const permission = Atom.make(true);
const requestId = "request-1" as RuntimeRequestId;
const brief: AgentTeamBrief = {
  revisionId: "rev-1",
  goal: "Ship it",
  doneWhen: ["Tests pass"],
  plan: "Do it",
  updatedAt: "2026-01-01T00:00:00.000Z",
  pendingApprovalRequestId: requestId,
};
const revised: AgentTeamBrief = { ...brief, revisionId: "rev-2", goal: "Ship it twice" };
const request = { requestId, dismissible: true } as unknown as PendingUserInput;

beforeEach(() => {
  harness.calls = [];
  harness.refusal = null;
  harness.permission = permission;
  appAtomRegistry.set(permission, true);
  appAtomRegistry.set(teamBriefDraftsAtom, {});
  appAtomRegistry.set(teamBriefAnswersAtom, {});
});

function setup(input: { connected?: boolean } = {}) {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const container = document.createElement("div");
  const root = createRoot(container);
  const render = (next: AgentTeamBrief) =>
    act(() =>
      root.render(
        <RegistryContext.Provider value={appAtomRegistry}>
          <TeamBriefCard
            environmentId={"env-1" as EnvironmentId}
            threadId={"thread-1" as ThreadId}
            workspaceRoot="/repo"
            canOperateThread
            connected={input.connected ?? true}
            request={request}
            brief={next}
            maxHeight={{ value: 600 } as never}
            cardProgress={{ value: 1 } as never}
            cardCoverage={{ value: 0 } as never}
            collapsed={false}
            onToggleCollapsed={() => {}}
          />
        </RegistryContext.Provider>,
      ),
    );
  render(brief);
  const button = (label: string) => {
    const found = [...container.querySelectorAll("button")].find(
      (entry) => entry.textContent === label,
    );
    if (!found) throw new Error(`No button ${label}`);
    return found;
  };
  const field = (label: string) => {
    const found = container.querySelector<HTMLTextAreaElement>(`[aria-label="${label}"]`);
    if (!found) throw new Error(`No field ${label}`);
    return found;
  };
  return {
    render,
    button,
    field,
    text: () => container.textContent ?? "",
    press: (label: string) => act(async () => button(label).click()),
    type: (label: string, value: string) =>
      act(async () => {
        const target = field(label);
        Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(
          target,
          value,
        );
        target.dispatchEvent(new Event("input", { bubbles: true }));
      }),
    [Symbol.dispose]() {
      act(() => root.unmount());
    },
  };
}

const approval = { threadId: "thread-1", revisionId: "rev-1", decision: "approve" };

it("approves the plan shown", async () => {
  using card = setup();
  await card.press("Approve plan");
  expect(harness.calls).toEqual([["answer", approval]]);
});

it("dismisses the request", async () => {
  using card = setup();
  await card.press("Dismiss");
  expect(harness.calls).toEqual([["dismiss", { threadId: "thread-1", requestId }]]);
});

it("sends feedback only once there is some", async () => {
  using card = setup();
  await card.press("Request changes");
  expect(card.button("Send").disabled).toBe(true);
  await card.type("What to change", " Smaller ");
  await card.press("Send");
  expect(harness.calls).toEqual([
    ["answer", { ...approval, decision: "request_changes", feedback: "Smaller" }],
  ]);
});

it("sends an edited plan, and only when it was edited", async () => {
  using card = setup();
  await card.press("Edit");
  await card.press("Approve my version");
  expect(harness.calls).toEqual([["answer", approval]]);
  // The request resolves, so the next plan can be answered.
  act(() => appAtomRegistry.set(teamBriefAnswersAtom, {}));
  await card.press("Edit");
  await card.type("Edit goal", "Mine");
  await card.press("Approve my version");
  expect(harness.calls[1]).toEqual([
    "answer",
    { ...approval, brief: { goal: "Mine", doneWhen: ["Tests pass"], plan: "Do it" } },
  ]);
});

it("says why an edit cannot be approved", async () => {
  using card = setup();
  await card.press("Edit");
  for (const [field, value, problem] of [
    ["Edit goal", "", "Write a goal."],
    ["Edit goal", "g".repeat(1001), "The goal can have at most 1000 characters."],
    ["Edit checks", "", "Add at least one check."],
    ["Edit checks", "a\n".repeat(21), "There can be at most 20 checks."],
    ["Edit checks", "c".repeat(501), "A check can have at most 500 characters."],
    ["Edit limits", "l".repeat(2001), "The limits can have at most 2000 characters."],
    ["Edit plan", "", "Write a plan."],
    ["Edit plan", "p".repeat(8001), "The plan can have at most 8000 characters."],
  ] as const) {
    await card.type(field, value);
    expect(card.text()).toContain(problem);
    expect(card.button("Approve my version").disabled).toBe(true);
    await card.press("Discard edits");
    await card.press("Edit");
  }
});

it("updates an untouched editor with a newer plan", async () => {
  using card = setup();
  await card.press("Edit");
  card.render(revised);
  expect(card.field("Edit goal").value).toBe("Ship it twice");
  expect(card.text()).not.toContain("The lead changed the plan");
});

it("keeps an edit over a newer plan until the user chooses", async () => {
  using card = setup();
  await card.press("Edit");
  await card.type("Edit goal", "Mine");
  card.render(revised);
  expect(card.field("Edit goal").value).toBe("Mine");
  expect(card.button("Approve my version").disabled).toBe(true);
  await card.press("Keep my version");
  await card.press("Approve my version");
  expect(harness.calls[0]?.[1]).toMatchObject({ revisionId: "rev-2", brief: { goal: "Mine" } });
});

it("holds feedback over a newer plan until the user has seen it", async () => {
  using card = setup();
  await card.press("Request changes");
  await card.type("What to change", "Smaller");
  card.render(revised);
  expect(card.field("What to change").value).toBe("Smaller");
  expect(card.button("Send").disabled).toBe(true);
  await card.press("See the new plan");
  expect(card.text()).toContain("Ship it twice");
  expect(harness.calls).toEqual([]);
});

it("keeps the text and says why after a refusal", async () => {
  harness.refusal = "This plan approval question is no longer current.";
  using card = setup();
  await card.press("Request changes");
  await card.type("What to change", "Smaller");
  await card.press("Send");
  expect(card.text()).toContain("Not answered: This plan approval question is no longer current.");
  expect(card.field("What to change").value).toBe("Smaller");
  expect(card.button("Send").disabled).toBe(false);
});

it("keeps unsent words across leaving the thread", async () => {
  {
    using card = setup();
    await card.press("Request changes");
    await card.type("What to change", "Smaller");
  }
  using card = setup();
  expect(card.field("What to change").value).toBe("Smaller");
});

it.each([
  { connected: false, permitted: true, reason: "Reconnect to the environment to answer." },
  { connected: true, permitted: false, reason: "This connection cannot submit answers." },
])("takes no answer: $reason", async ({ connected, permitted, reason }) => {
  appAtomRegistry.set(permission, permitted);
  using card = setup({ connected });
  for (const label of ["Approve plan", "Request changes", "Edit", "Dismiss"]) {
    expect(card.button(label).disabled).toBe(true);
  }
  expect(card.text()).toContain(reason);
});
