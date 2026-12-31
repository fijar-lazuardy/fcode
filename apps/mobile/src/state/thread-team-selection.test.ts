import { newAgentTeam } from "@t3tools/client-runtime/state/agent-teams";
import { AgentTeamId, EnvironmentId, ProviderInstanceId, ThreadId } from "@t3tools/contracts";
import * as Schema from "effect/Schema";
import * as Effect from "effect/Effect";
import { beforeEach, expect, it, vi } from "vite-plus/test";

class Busy extends Schema.TaggedError<Busy>()("Busy", { message: Schema.String }) {}

const mocks = vi.hoisted(() => ({
  calls: [] as Array<readonly [string, unknown]>,
  fail: new Set<string>(),
  alert: vi.fn(),
  write: vi.fn(),
  release: vi.fn(),
}));
vi.mock("../components/ui/Dialog", () => ({ alert: mocks.alert }));
vi.mock("./atom-registry", () => ({ appAtomRegistry: {} }));
vi.mock("./use-composer-drafts", () => ({
  updateComposerDraftSettings: mocks.write,
  releaseComposerDraftModelSelection: mocks.release,
}));
vi.mock("./threads", () => {
  const command = (name: string) => ({
    label: name,
    run: (_registry: unknown, value: { readonly input: unknown }) =>
      Effect.suspend(() => {
        mocks.calls.push([name, value.input]);
        return mocks.fail.has(name) ? Effect.fail(new Busy({ message: "busy" })) : Effect.void;
      }),
  });
  return {
    threadEnvironment: {
      updateMetadata: command("metadata"),
      setModelSelection: command("model"),
    },
  };
});

import { selectThreadTeam } from "./thread-team-selection";

const lead = { instanceId: ProviderInstanceId.make("claude"), model: "sonnet" };
const team = { id: AgentTeamId.make("mixed"), team: newAgentTeam(lead) };
const threadId = ThreadId.make("thread");
const select = (input: Partial<Parameters<typeof selectThreadTeam>[0]>) =>
  selectThreadTeam({
    environmentId: EnvironmentId.make("environment"),
    threadId,
    currentTeamId: null,
    currentModel: { instanceId: ProviderInstanceId.make("codex"), model: "gpt" },
    team,
    ...input,
  });

beforeEach(() => {
  mocks.calls.length = 0;
  mocks.fail.clear();
  vi.clearAllMocks();
});

it("sets the team, then moves the thread to its lead on another provider", async () => {
  await select({});
  expect(mocks.calls).toEqual([
    ["metadata", { threadId, agentTeamId: team.id }],
    ["model", { threadId, modelSelection: lead }],
  ]);
  expect(mocks.alert).not.toHaveBeenCalled();
});

it("keeps the model when leaving a team or when it already is the lead", async () => {
  await select({ currentTeamId: team.id, team: null });
  await select({ currentModel: lead });
  expect(mocks.calls).toEqual([
    ["metadata", { threadId, agentTeamId: null }],
    ["metadata", { threadId, agentTeamId: team.id }],
  ]);
});

it("does nothing for the team already in use", async () => {
  await select({ currentTeamId: team.id });
  await select({ team: null });
  expect(mocks.calls).toEqual([]);
});

it("says so when the model is refused, and changes no model when the team is", async () => {
  mocks.fail.add("model");
  await select({});
  expect(mocks.alert).toHaveBeenCalledWith("Model not changed", expect.stringContaining("busy"));
  expect(mocks.release).toHaveBeenCalledOnce();

  mocks.calls.length = 0;
  mocks.fail.add("metadata");
  await select({});
  expect(mocks.calls.map(([name]) => name)).toEqual(["metadata"]);
  expect(mocks.alert).toHaveBeenLastCalledWith("Team not changed", "busy");
});
