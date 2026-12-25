import {
  AgentTeamId,
  DEFAULT_SERVER_SETTINGS,
  EnvironmentId,
  ProviderInstanceId,
  type AgentTeam,
  type ServerSettings,
  type ServerSettingsPatch,
} from "@t3tools/contracts";
import { newAgentTeam, setTeamRoleModel } from "@t3tools/client-runtime/state/agent-teams";
import { AsyncResult } from "effect/reactivity";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

const mocks = vi.hoisted(() => ({
  configs: new Map<string, { settings: ServerSettings }>(),
  offline: new Set<string>(),
  readOnly: new Set<string>(),
  sent: [] as { environmentId: string; patch: ServerSettingsPatch }[],
  refuse: null as string | null,
}));

vi.mock("./atom-registry", async () => {
  const { AtomRegistry } = await import("effect/reactivity");
  return { appAtomRegistry: AtomRegistry.make() };
});
vi.mock("./server", async () => {
  const { Atom } = await import("effect/reactivity");
  return {
    environmentServerConfigsAtom: Atom.readable(() => mocks.configs),
    serverEnvironment: { updateSettings: {} },
  };
});
vi.mock("./presentation", async () => {
  const { Atom } = await import("effect/reactivity");
  return {
    environmentPresentations: {
      presentationsAtom: Atom.readable(() => ({
        get: (id: string) => ({
          connection: { phase: mocks.offline.has(id) ? "offline" : "connected" },
        }),
      })),
    },
  };
});
vi.mock("./session", () => ({
  readEnvironmentScope: (id: string) => !mocks.readOnly.has(id),
}));
// The server replaces each team it is sent whole; its answer is its settings after the patch.
const servers = new Map<string, ServerSettings>();
vi.mock("@t3tools/client-runtime/state/runtime", async (original) => ({
  ...(await original()),
  runAtomCommand: async (
    _registry: unknown,
    _command: unknown,
    { environmentId, input }: { environmentId: string; input: { patch: ServerSettingsPatch } },
  ) => {
    mocks.sent.push({ environmentId, patch: input.patch });
    if (mocks.refuse !== null) return AsyncResult.fail(new Error(mocks.refuse));
    const before = servers.get(environmentId)!;
    const { agentTeams = {}, ...rest } = input.patch;
    const teams = { ...before.agentTeams } as Record<string, AgentTeam>;
    for (const [id, team] of Object.entries(agentTeams)) {
      if (team === null) delete teams[id];
      else teams[id] = team;
    }
    const after = { ...before, ...rest, agentTeams: teams } as ServerSettings;
    servers.set(environmentId, after);
    return AsyncResult.success(after);
  },
}));

import {
  addTeam,
  duplicateTeam,
  editTeam,
  removeTeam,
} from "../features/settings/agentTeamSettings";
import { writeTeamSettings } from "./agent-team-writer";

const id = AgentTeamId.make("mixed");
const sonnet = { instanceId: ProviderInstanceId.make("claude"), model: "sonnet" };
const haiku = { instanceId: ProviderInstanceId.make("claude"), model: "haiku" };
const mixed = {
  ...newAgentTeam(sonnet),
  name: "Mixed",
  steps: ["review", "research"],
  fromNewerServer: { n: 1 },
  roles: { review: { modelSelection: haiku, instructions: "Be strict." } },
} as AgentTeam;

let next = 0;
// Each test has servers of its own, so nothing held from an earlier save applies.
function servers2(defaultTeam: AgentTeamId | null = null) {
  const environments = [EnvironmentId.make(`a${++next}`), EnvironmentId.make(`b${next}`)] as const;
  for (const environmentId of environments) {
    const settings = {
      ...DEFAULT_SERVER_SETTINGS,
      agentTeams: { [id]: mixed },
      defaultAgentTeamId: defaultTeam,
    };
    servers.set(environmentId, settings);
    mocks.configs.set(environmentId, { settings });
  }
  return environments;
}
const teamOn = (environmentId: string) => servers.get(environmentId)!.agentTeams[id]!;

beforeEach(() => {
  mocks.sent.length = 0;
  mocks.offline.clear();
  mocks.readOnly.clear();
  mocks.refuse = null;
});

describe("writeTeamSettings", () => {
  it("writes only to the team's own server, keeping unknown fields and steps", async () => {
    const [a, b] = servers2();
    await writeTeamSettings(
      a,
      editTeam(id, (team) => ({ ...team, name: "Renamed" })),
    );
    expect(mocks.sent).toEqual([
      { environmentId: a, patch: { agentTeams: { [id]: { ...mixed, name: "Renamed" } } } },
    ]);
    expect(teamOn(b)).toBe(mixed);
  });

  it("adds, duplicates and deletes a team", async () => {
    const [a] = servers2();
    const added = AgentTeamId.make("added");
    const copy = AgentTeamId.make("copy");
    await writeTeamSettings(a, addTeam(added, newAgentTeam(sonnet)));
    await writeTeamSettings(a, duplicateTeam(id, copy));
    expect(servers.get(a)!.agentTeams[added]?.name).toBe("New team");
    expect(servers.get(a)!.agentTeams[copy]).toEqual({ ...mixed, name: "Mixed copy" });
    await writeTeamSettings(a, removeTeam(copy));
    expect(mocks.sent.at(-1)?.patch).toEqual({ agentTeams: { [copy]: null } });
  });

  it("clears the default with the team it was", async () => {
    const [a] = servers2(id);
    await writeTeamSettings(a, removeTeam(id));
    expect(mocks.sent[0]?.patch).toEqual({
      agentTeams: { [id]: null },
      defaultAgentTeamId: null,
    });
  });

  it("clears a role and keeps the rest of the team", async () => {
    const [a] = servers2();
    await writeTeamSettings(
      a,
      editTeam(id, (team) => setTeamRoleModel(team, "review", null)),
    );
    expect(teamOn(a)).toEqual({ ...mixed, roles: {} });
  });

  it("makes each save from the last answer, before the stream brings it", async () => {
    const [a] = servers2();
    await Promise.all([
      writeTeamSettings(
        a,
        editTeam(id, (team) => ({ ...team, name: "Renamed" })),
      ),
      writeTeamSettings(
        a,
        editTeam(id, (team) => ({ ...team, maxParallel: 2 })),
      ),
    ]);
    expect(teamOn(a)).toEqual({ ...mixed, name: "Renamed", maxParallel: 2 });
  });

  it("keeps a change made elsewhere to another field", async () => {
    const [a] = servers2();
    await writeTeamSettings(
      a,
      editTeam(id, (team) => ({ ...team, maxParallel: 2 })),
    );
    const elsewhere = { ...teamOn(a), flow: "fixed" as const };
    const settings = { ...servers.get(a)!, agentTeams: { [id]: elsewhere } };
    servers.set(a, settings);
    mocks.configs.set(a, { settings });
    await writeTeamSettings(
      a,
      editTeam(id, (team) => ({ ...team, name: "Renamed" })),
    );
    expect(teamOn(a)).toEqual({ ...elsewhere, name: "Renamed" });
  });

  it("sends nothing for a team that is gone", async () => {
    const [a] = servers2();
    const gone = AgentTeamId.make("gone");
    for (const change of [editTeam(gone, (team) => team), removeTeam(gone)]) {
      expect(await writeTeamSettings(a, change)).toEqual({ status: "gone" });
    }
    expect(mocks.sent).toEqual([]);
  });

  it.each([
    ["offline", "This server is offline. Reconnect to change its teams."],
    ["readOnly", "This session can view this server's teams but can't change them."],
  ] as const)("refuses while %s", async (set, error) => {
    const [a] = servers2();
    mocks[set].add(a);
    expect(await writeTeamSettings(a, removeTeam(id))).toEqual({ status: "refused", error });
    expect(mocks.sent).toEqual([]);
  });

  it("says why the server refused", async () => {
    const [a] = servers2();
    mocks.refuse = "Managed.";
    expect(await writeTeamSettings(a, removeTeam(id))).toEqual({
      status: "refused",
      error: "Managed.",
    });
  });
});
