import type {
  EnvironmentId,
  OrchestrationV2Subagent,
  OrchestrationV2TeamProgress,
  ThreadId,
} from "@t3tools/contracts";
import type { AtomCommandResult } from "@t3tools/client-runtime/state/runtime";
import * as Cause from "effect/Cause";
import * as Option from "effect/Option";
import { AsyncResult, Atom } from "effect/reactivity";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

const harness = vi.hoisted(() => ({
  thread: null as unknown,
  config: null as unknown,
  state: null as unknown,
}));

vi.mock("../connection/runtime", () => ({ connectionAtomRuntime: {} }));
vi.mock("./server", () => ({ serverEnvironment: { configValueAtom: () => harness.config } }));
vi.mock("./shell", () => ({ environmentShell: {} }));
vi.mock("./threads", () => ({
  environmentThreads: { stateAtom: () => harness.state },
  environmentThreadDetails: { quietThreadAtom: () => harness.thread },
}));
vi.mock("@t3tools/client-runtime/state/orchestration", () => ({
  createTeamProgressAtoms: () => () => null,
}));

import { scopedThreadKey } from "../lib/scopedEntities";
import { appAtomRegistry } from "./atom-registry";
import { deriveTeamChildren } from "./team-children";
import {
  isTeamStepChanging,
  loadedTeamChild,
  sendTeamStepSkip,
  teamChildrenAtom,
  teamStepChangesAtom,
} from "./team-progress";

const environmentId = "env-team-progress" as EnvironmentId;
const threadId = "lead" as ThreadId;
const childId = "child" as ThreadId;
const verdict = { outcome: "fail", checks: [], findings: [], briefRevisionId: "r" };

const task = (id: string, extra: Partial<OrchestrationV2Subagent> = {}) =>
  ({
    id,
    origin: "app_owned",
    childThreadId: childId,
    role: "review",
    ...extra,
  }) as OrchestrationV2Subagent;

describe("team children", () => {
  it("takes the role from the first task and the verdict from the newest", () => {
    const tasks = [
      task("one", { briefRevisionId: "r", modelSelection: { model: "a" } as never }),
      task("two", { role: "general", reviewVerdict: verdict }),
      task("three", { role: "general", modelSelection: { model: "b" } as never }),
    ];
    expect(deriveTeamChildren(tasks, true).get(childId)).toMatchObject({
      role: "review",
      modelSelection: { model: "b" },
      verdict,
      verdictTaskId: "two",
    });
  });

  it("keeps a former team's workers and no one else's", () => {
    expect(deriveTeamChildren([task("one")], false).size).toBe(0);
    expect(deriveTeamChildren([task("one", { briefRevisionId: "r" })], false).size).toBe(1);
    expect(deriveTeamChildren([task("one", { reviewVerdict: verdict })], false).size).toBe(1);
    expect(deriveTeamChildren([task("one", { role: undefined })], true).size).toBe(0);
  });

  it("has none on a server without teams", () => {
    const config = (agentTeams: boolean) => ({ environment: { capabilities: { agentTeams } } });
    const thread = Atom.make({
      projection: { thread: { agentTeamId: "m" }, subagents: [task("one")] },
    });
    const capability = Atom.make(config(false));
    harness.thread = thread;
    harness.config = capability;
    const children = teamChildrenAtom({ environmentId, threadId });
    const release = appAtomRegistry.mount(children);
    expect(appAtomRegistry.get(children).size).toBe(0);
    appAtomRegistry.set(capability, config(true));
    expect(appAtomRegistry.get(children).size).toBe(1);
    release();
  });
});

describe("a worker's role from its parent", () => {
  const parent = { environmentId, threadId };
  const loaded = (subagents: ReadonlyArray<OrchestrationV2Subagent>) =>
    AsyncResult.success({
      data: Option.some({ thread: { agentTeamId: "m" }, subagents }),
    });

  it("never loads a parent that is not loaded", () => {
    let reads = 0;
    harness.state = Atom.make(() => {
      reads += 1;
      return loaded([task("one")]);
    });
    expect(loadedTeamChild(parent, childId)).toBeUndefined();
    expect(reads).toBe(0);
  });

  it("reads a loaded parent", () => {
    const state = Atom.make(loaded([task("one")]));
    harness.state = state;
    const release = appAtomRegistry.mount(state);
    expect(loadedTeamChild(parent, childId)?.role).toBe("review");
    expect(loadedTeamChild(parent, "other" as ThreadId)).toBeNull();
    release();
  });
});

describe("skipping a step", () => {
  const step = { step: "review", state: "todo" as const, canSkip: true, canUndo: false };
  const progress: OrchestrationV2TeamProgress = { steps: [step], rounds: null };
  const atom = teamStepChangesAtom(scopedThreadKey(environmentId, threadId));
  const send = (result: () => Promise<AtomCommandResult<unknown, unknown>>) =>
    sendTeamStepSkip({
      environmentId,
      threadId,
      step: "review",
      skipped: true,
      progress,
      send: result,
      describeError: (error) => (error as Error).message,
    });
  const change = () => appAtomRegistry.get(atom).steps.review;

  beforeEach(() => appAtomRegistry.set(atom, { steps: {}, refusal: null }));

  it("sends once and stays changing until newer progress", async () => {
    let finish!: () => void;
    let sent = 0;
    const answer = () => {
      sent += 1;
      return new Promise<AtomCommandResult<unknown, unknown>>((resolve) => {
        finish = () => resolve(AsyncResult.success(null));
      });
    };
    const first = send(answer);
    await send(answer);
    expect(sent).toBe(1);
    expect(isTeamStepChanging(change(), step, { ...progress })).toBe(true);
    finish();
    await first;
    expect(isTeamStepChanging(change(), step, progress)).toBe(true);
    expect(isTeamStepChanging(change(), step, { ...progress })).toBe(false);
  });

  it("keeps the server's reason for a refusal", async () => {
    await send(async () => AsyncResult.failure(Cause.fail(new Error("No."))));
    expect(appAtomRegistry.get(atom)).toEqual({
      steps: {},
      refusal: { skipped: true, reason: "No." },
    });
  });
});
