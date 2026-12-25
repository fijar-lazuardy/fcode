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
  presentationsAtom: null as unknown,
  readOnly: new Set<string>(),
  sent: [] as { environmentId: string; patch: ServerSettingsPatch }[],
  refuse: null as string | null,
  // Answers wait here until a test releases them.
  held: null as Array<() => void> | null,
  configsAtom: null as unknown,
}));

vi.mock("./atom-registry", async () => {
  const { AtomRegistry } = await import("effect/reactivity");
  return { appAtomRegistry: AtomRegistry.make() };
});
vi.mock("./server", async () => {
  const { Atom } = await import("effect/reactivity");
  const configsAtom = Atom.make<ReadonlyMap<string, unknown>>(new Map()).pipe(Atom.keepAlive);
  mocks.configsAtom = configsAtom;
  return {
    environmentServerConfigsAtom: configsAtom,
    serverEnvironment: { updateSettings: {} },
  };
});
vi.mock("./presentation", async () => {
  const { Atom } = await import("effect/reactivity");
  const presentations = () => ({
    get: (id: string) => ({
      connection: { phase: mocks.offline.has(id) ? "offline" : "connected" },
    }),
  });
  const presentationsAtom = Atom.make(presentations()).pipe(Atom.keepAlive);
  mocks.presentationsAtom = presentationsAtom;
  return { environmentPresentations: { presentationsAtom } };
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
    if (mocks.held) await new Promise<void>((release) => mocks.held!.push(release));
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
import { appAtomRegistry } from "./atom-registry";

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

/** The config stream brings `settings`, decoded anew as a real one is. */
function stream(environmentId: string, settings: ServerSettings) {
  const decoded = { ...settings, agentTeams: structuredClone(settings.agentTeams) };
  mocks.configs.set(environmentId, { settings: decoded });
  appAtomRegistry.set(mocks.configsAtom as never, new Map(mocks.configs) as never);
}
/** The server changes on its own, as when another client saves. */
function changeElsewhere(environmentId: string, change: (team: AgentTeam) => AgentTeam) {
  const before = servers.get(environmentId)!;
  const after = { ...before, agentTeams: { [id]: change(before.agentTeams[id]!) } };
  servers.set(environmentId, after);
  return after;
}
function setOffline(environmentId: string, offline: boolean) {
  if (offline) mocks.offline.add(environmentId);
  else mocks.offline.delete(environmentId);
  const get = (id: string) => ({
    connection: { phase: mocks.offline.has(id) ? "offline" : "connected" },
  });
  appAtomRegistry.set(mocks.presentationsAtom as never, { get } as never);
}
const rename = (name: string) => editTeam(id, (team) => ({ ...team, name }));
const parallel = (maxParallel: number) => editTeam(id, (team) => ({ ...team, maxParallel }));
const flow = editTeam(id, (team) => ({ ...team, flow: "fixed" as const }));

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
    stream(environmentId, settings);
  }
  return environments;
}
const teamOn = (environmentId: string) => servers.get(environmentId)!.agentTeams[id]!;

beforeEach(() => {
  mocks.sent.length = 0;
  mocks.offline.clear();
  mocks.readOnly.clear();
  mocks.refuse = null;
  mocks.held = null;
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
    stream(a, settings);
    await writeTeamSettings(
      a,
      editTeam(id, (team) => ({ ...team, name: "Renamed" })),
    );
    expect(teamOn(a)).toEqual({ ...elsewhere, name: "Renamed" });
  });

  it("keeps a save that answers after the stream brought the one before it", async () => {
    const [a] = servers2();
    await writeTeamSettings(a, rename("Renamed"));
    const first = servers.get(a)!;
    mocks.held = [];
    const second = writeTeamSettings(a, parallel(2));
    await vi.waitFor(() => expect(mocks.held).toHaveLength(1));
    stream(a, first);
    mocks.held[0]!();
    await second;
    mocks.held = null;
    await writeTeamSettings(a, flow);
    expect(teamOn(a)).toEqual({ ...mixed, name: "Renamed", maxParallel: 2, flow: "fixed" });
  });

  it("keeps a save during which an unrelated config event arrived", async () => {
    const [a] = servers2();
    const before = servers.get(a)!;
    mocks.held = [];
    const first = writeTeamSettings(a, rename("Renamed"));
    await vi.waitFor(() => expect(mocks.held).toHaveLength(1));
    stream(a, before);
    mocks.held[0]!();
    await first;
    mocks.held = null;
    await writeTeamSettings(a, parallel(2));
    expect(teamOn(a)).toEqual({ ...mixed, name: "Renamed", maxParallel: 2 });
  });

  it("keeps its own newer save when the stream echoes an older one to the same field", async () => {
    const [a] = servers2();
    await writeTeamSettings(a, rename("One"));
    const first = servers.get(a)!;
    await writeTeamSettings(a, rename("Two"));
    stream(a, first);
    await writeTeamSettings(a, parallel(2));
    expect(teamOn(a)).toEqual({ ...mixed, name: "Two", maxParallel: 2 });
  });

  it("lets a change made elsewhere win before the stream shows our save", async () => {
    const [a] = servers2();
    await writeTeamSettings(a, rename("Ours"));
    const ours = servers.get(a)!;
    const theirs = changeElsewhere(a, (team) => ({ ...team, name: "Theirs" }));
    stream(a, ours);
    stream(a, theirs);
    await writeTeamSettings(a, parallel(2));
    expect(teamOn(a)).toEqual({ ...mixed, name: "Theirs", maxParallel: 2 });
  });

  it("keeps the unshown save beside a change made elsewhere to another field", async () => {
    const [a] = servers2();
    await writeTeamSettings(a, rename("Ours"));
    // The stream skipped straight to a state made after ours.
    stream(
      a,
      changeElsewhere(a, (team) => ({ ...team, flow: "fixed" })),
    );
    await writeTeamSettings(a, parallel(2));
    expect(teamOn(a)).toEqual({ ...mixed, name: "Ours", flow: "fixed", maxParallel: 2 });
  });

  it("keeps a change made elsewhere that the stream brings, with ours, before our answer", async () => {
    const [a] = servers2();
    mocks.held = [];
    const first = writeTeamSettings(a, rename("Ours"));
    await vi.waitFor(() => expect(mocks.held).toHaveLength(1));
    stream(
      a,
      changeElsewhere(a, (team) => ({ ...team, flow: "fixed" })),
    );
    mocks.held[0]!();
    await first;
    mocks.held = null;
    await writeTeamSettings(a, parallel(2));
    expect(teamOn(a)).toEqual({ ...mixed, name: "Ours", flow: "fixed", maxParallel: 2 });
  });

  it("keeps the save before a refused one", async () => {
    const [a] = servers2();
    await writeTeamSettings(a, rename("Renamed"));
    mocks.refuse = "Managed.";
    await writeTeamSettings(a, parallel(2));
    mocks.refuse = null;
    await writeTeamSettings(a, flow);
    expect(teamOn(a)).toEqual({ ...mixed, name: "Renamed", flow: "fixed" });
  });

  it("forgets an unshown save once the connection drops", async () => {
    const [a] = servers2();
    const before = servers.get(a)!;
    await writeTeamSettings(a, rename("Ours"));
    setOffline(a, true);
    // Reverted elsewhere while away, so the new snapshot looks like the last thing streamed.
    servers.set(a, before);
    setOffline(a, false);
    await writeTeamSettings(a, parallel(2));
    expect(teamOn(a)).toEqual({ ...mixed, maxParallel: 2 });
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
