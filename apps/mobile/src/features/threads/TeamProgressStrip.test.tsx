import { RegistryContext } from "@effect/atom-react";
import type { EnvironmentId, OrchestrationV2TeamProgress, ThreadId } from "@t3tools/contracts";
import * as Cause from "effect/Cause";
import { AsyncResult, Atom } from "effect/reactivity";
import type { ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, expect, it, vi } from "vite-plus/test";

const harness = vi.hoisted(() => ({
  calls: [] as Array<unknown>,
  answer: null as null | (() => Promise<unknown>),
  progress: null as unknown,
  permission: null as unknown,
  focused: true,
}));

type Children = { children?: ReactNode };
type Press = Children & {
  accessibilityLabel?: string;
  disabled?: boolean;
  onPress: () => void;
};

vi.mock("react-native", () => ({
  View: ({ children }: Children) => <div>{children}</div>,
  ScrollView: ({ children }: Children) => <div>{children}</div>,
  Pressable: (props: Press) => (
    <button type="button" aria-label={props.accessibilityLabel} onClick={props.onPress}>
      {props.children}
    </button>
  ),
  useWindowDimensions: () => ({ fontScale: 1, height: 900 }),
}));
vi.mock("@react-navigation/native", () => ({ useIsFocused: () => harness.focused }));
vi.mock("../../components/ui/AppText", () => ({
  AppText: ({ children }: Children) => <span>{children}</span>,
}));
vi.mock("../../components/ui/AppSymbol", () => ({
  SymbolView: (props: { name: string }) => <i data-icon={props.name} />,
}));
vi.mock("../../components/ui/Button", () => ({
  Button: (props: Press & { label: string }) => (
    <button
      type="button"
      aria-label={props.accessibilityLabel}
      disabled={props.disabled}
      onClick={props.onPress}
    >
      {props.label}
    </button>
  ),
}));
vi.mock("../../connection/runtime", () => ({ connectionAtomRuntime: {} }));
vi.mock("../../state/server", () => ({ serverEnvironment: {} }));
vi.mock("../../state/shell", () => ({ environmentShell: {} }));
vi.mock("../../state/threads", () => ({ environmentThreadDetails: {} }));
vi.mock("@t3tools/client-runtime/state/orchestration", () => ({
  createTeamProgressAtoms: () => () => harness.progress,
}));
vi.mock("../../state/orchestration", () => ({
  orchestrationEnvironment: {
    setTeamStepSkipped: { permissionAtom: () => harness.permission },
  },
}));
vi.mock("../../state/use-atom-command", () => ({
  useAtomCommand: () => (value: { input: unknown }) => {
    harness.calls.push(value.input);
    return harness.answer?.() ?? Promise.resolve(AsyncResult.success(null));
  },
}));

import { appAtomRegistry } from "../../state/atom-registry";
import { teamStepChangesAtom } from "../../state/team-progress";
import { scopedThreadKey } from "../../lib/scopedEntities";
import { TeamProgressStrip } from "./TeamProgressStrip";

const environmentId = "env-1" as EnvironmentId;
const threadId = "thread-1" as ThreadId;
const permission = Atom.make(true);
const progressAtom = Atom.make(AsyncResult.success<OrchestrationV2TeamProgress | null>(null));
let mounted = 0;
const counted = Atom.make((get) => {
  mounted += 1;
  get.addFinalizer(() => (mounted -= 1));
  return get(progressAtom);
}).pipe(Atom.setIdleTTL(0));

const step = (
  name: string,
  state: string,
  can: { canSkip?: boolean; canUndo?: boolean } = {},
): OrchestrationV2TeamProgress["steps"][number] => ({
  step: name,
  state: state as "todo",
  canSkip: false,
  canUndo: false,
  ...can,
});
const fixed: OrchestrationV2TeamProgress = {
  steps: [
    step("research", "done"),
    step("plan", "skipped", { canUndo: true }),
    step("implementation", "running"),
    step("review", "todo", { canSkip: true }),
    step("advisor", "parked"),
  ],
  rounds: { used: 0, limit: 2, waiting: false },
};

const publish = (progress: OrchestrationV2TeamProgress | null) =>
  act(() => appAtomRegistry.set(progressAtom, AsyncResult.success(progress)));

beforeEach(() => {
  harness.calls = [];
  harness.answer = null;
  harness.progress = counted;
  harness.permission = permission;
  harness.focused = true;
  appAtomRegistry.set(permission, true);
  appAtomRegistry.set(progressAtom, AsyncResult.success(fixed));
  appAtomRegistry.set(teamStepChangesAtom(scopedThreadKey(environmentId, threadId)), {
    steps: {},
    refusal: null,
  });
});

function setup(input: { connected?: boolean; canOperate?: boolean; covered?: boolean } = {}) {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const container = document.createElement("div");
  const root = createRoot(container);
  const render = (covered = input.covered ?? false) =>
    act(() =>
      root.render(
        <RegistryContext.Provider value={appAtomRegistry}>
          <TeamProgressStrip
            environmentId={environmentId}
            threadId={threadId}
            covered={covered}
            canOperateThread={input.canOperate ?? true}
            connected={input.connected ?? true}
          />
        </RegistryContext.Provider>,
      ),
    );
  render();
  const button = (label: string) => {
    const found = container.querySelector<HTMLButtonElement>(`[aria-label="${label}"]`);
    if (!found) throw new Error(`No button ${label}`);
    return found;
  };
  return {
    render,
    button,
    text: () => container.textContent ?? "",
    icons: () =>
      [...container.querySelectorAll("[data-icon]")].map((icon) => icon.getAttribute("data-icon")),
    press: (label: string) => act(async () => button(label).click()),
    open: () => act(async () => container.querySelector("button")!.click()),
    [Symbol.dispose]() {
      act(() => root.unmount());
    },
  };
}

it("shows each step's state in words and shapes", async () => {
  using strip = setup();
  expect(strip.text()).toContain("Team steps · Implementation: running");
  expect(strip.text()).toContain("2/5");
  expect(strip.text()).not.toContain("Research");
  await strip.open();
  for (const text of [
    "Researchdone",
    "Planningskipped",
    "Implementationrunning",
    "Reviewto do",
    "Advisorparked",
  ]) {
    expect(strip.text()).toContain(text);
  }
  expect(strip.icons()).toEqual(
    expect.arrayContaining(["checkmark.circle", "minus", "circle.inset.filled", "circle"]),
  );
});

it("skips and undoes a step, which changes until fresh progress shows it", async () => {
  using strip = setup();
  await strip.open();
  let finish!: (result: unknown) => void;
  harness.answer = () => new Promise((resolve) => (finish = resolve));
  await strip.press("Skip this step: Review");
  expect(harness.calls).toEqual([{ threadId, step: "review", skipped: true }]);
  expect(strip.button("Skip this step: Review").disabled).toBe(true);
  expect(strip.text()).toContain("Reviewchanging…");
  // Answered, but the progress on screen is still the old one.
  await act(async () => finish(AsyncResult.success(null)));
  expect(strip.text()).toContain("Reviewchanging…");
  publish({ ...fixed, steps: [step("review", "skipped", { canUndo: true })] });
  expect(strip.text()).toContain("Reviewskipped");

  harness.answer = null;
  await strip.press("Undo skip: Review");
  expect(harness.calls[1]).toEqual({ threadId, step: "review", skipped: false });
});

it("shows why the server refused", async () => {
  using strip = setup();
  await strip.open();
  harness.answer = () =>
    Promise.resolve(AsyncResult.failure(Cause.fail(new Error("The review is running."))));
  await strip.press("Skip this step: Review");
  expect(strip.text()).toContain("Not skipped: The review is running.");
  expect(strip.button("Skip this step: Review").disabled).toBe(false);
  await strip.press("Undo skip: Planning");
  expect(strip.text()).toContain("Skip not undone: The review is running.");
});

it.each([
  ["offline", { connected: false }],
  ["without the operate permission", { canOperate: false }],
])("offers no change %s", async (_, input) => {
  using strip = setup(input);
  await strip.open();
  expect(strip.button("Skip this step: Review").disabled).toBe(true);
  expect(strip.button("Undo skip: Planning").disabled).toBe(true);
});

it("offers no change that the command's scope refuses", async () => {
  appAtomRegistry.set(permission, false);
  using strip = setup();
  await strip.open();
  expect(strip.button("Skip this step: Review").disabled).toBe(true);
});

it.each([
  [0, "This team allows no fix after a failed review. Reply to let it go on."],
  [1, "The lead used its one fix round. Reply to let it go on."],
  [2, "The lead used its 2 fix rounds. Reply to let it go on."],
])("says an Auto team waits after %i rounds", (limit, text) => {
  appAtomRegistry.set(
    progressAtom,
    AsyncResult.success({ steps: [], rounds: { used: limit, limit, waiting: true } }),
  );
  using strip = setup();
  expect(strip.text()).toBe(text);
});

it("shows nothing without steps or a wait, with no team, or when covered", () => {
  using strip = setup();
  strip.render(true);
  expect(strip.text()).toBe("");
  strip.render(false);
  expect(strip.text()).not.toBe("");
  publish({ steps: [], rounds: null });
  expect(strip.text()).toBe("");
  publish(null);
  expect(strip.text()).toBe("");
});

it("stops reading while another screen is on top", async () => {
  using strip = setup();
  expect(mounted).toBe(1);
  harness.focused = false;
  await act(async () => strip.render(false));
  expect(mounted).toBe(0);
  expect(strip.text()).toContain("Team steps");
});
