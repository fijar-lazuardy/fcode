import { DEFAULT_SERVER_SETTINGS } from "@t3tools/contracts";
import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vite-plus/test";

const { Children, mocks } = vi.hoisted(() => ({
  Children: ({ children }: { children?: ReactNode }) => children,
  mocks: {
    capabilities: { agentTeams: true } as Record<string, boolean>,
    phase: "connected",
    writeDenied: false,
    locked: [] as string[],
    status: "ready",
    alert: vi.fn(),
    goBack: vi.fn(),
    settings: null as unknown,
  },
}));

vi.mock("react-native-reanimated", () => ({
  default: { View: Children },
  ReduceMotion: {},
  useAnimatedStyle: () => ({}),
  withTiming: (value: number) => value,
}));
vi.mock("./components/SettingsDragHandle", () => ({
  SettingsDragHandle: (props: { title: string; onStep: (direction: "up" | "down") => void }) => (
    <button onClick={() => props.onStep("up")}>Move {props.title} up</button>
  ),
}));
vi.mock("react-native", () => ({
  Platform: { OS: "android" },
  View: Children,
  Pressable: Children,
}));
vi.mock("@react-navigation/native", async () => {
  const { useEffect } = await import("react");
  return {
    StackActions: { replace: vi.fn() },
    useFocusEffect: (effect: () => void) => useEffect(effect),
    useNavigation: () => ({ navigate: vi.fn(), goBack: mocks.goBack }),
  };
});
vi.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => ({ bottom: 0 }) }));
vi.mock("../../components/ui/Dialog", () => ({ alert: mocks.alert }));
vi.mock("../../components/ui/AppText", () => ({
  AppText: Children,
  AppTextInput: ({ editable, value }: { editable: boolean; value: string }) => (
    <input readOnly disabled={!editable} value={value} />
  ),
}));
vi.mock("../../components/ui/AppSymbol", () => ({ SymbolView: () => null }));
vi.mock("../../components/ui/Menu", () => ({ Menu: Children }));
vi.mock("../../components/ui/ScreenScrollView", () => ({ ScreenScrollView: Children }));
const { Row } = vi.hoisted(() => ({
  Row: (props: { label: string; description?: string; detail?: string; disabled?: boolean }) => (
    <button disabled={props.disabled}>
      {props.label} {props.description} {props.detail}
    </button>
  ),
}));
vi.mock("../../components/ui/ListRow", () => ({ ListRow: Row }));
vi.mock("../../components/ui/ListActionRow", () => ({ ListActionRow: Row }));
vi.mock("../../components/ui/ListChoiceRow", () => ({ ListChoiceRow: Row }));
vi.mock("./components/SettingsSwitchRow", () => ({ SettingsSwitchRow: Row }));
vi.mock("./components/SettingsScreen", () => ({ SettingsScreen: Children }));
vi.mock("./components/SettingsSection", () => ({
  SettingsSection: (props: { title?: string; footer?: string; children?: ReactNode }) => (
    <section>
      {props.title} {props.children} {props.footer}
    </section>
  ),
}));
vi.mock("./components/SettingsEnvironmentFilterHeader", () => ({
  useSettingsEnvironmentMenu: () => null,
}));
vi.mock("./settings-environment-filter", () => ({
  useSettingsEnvironmentFilter: () => ({ selectedIds: null }),
}));
vi.mock("../threads/ThreadSettingsSheet", () => ({ ThreadSettingsPickerScreen: () => null }));
const config = () => ({
  environment: { capabilities: mocks.capabilities },
  managedPolicy: { organization: "Acme", lockedSettings: mocks.locked },
  providers: [
    {
      instanceId: "claudeAgent",
      driver: "claudeAgent",
      enabled: true,
      installed: true,
      status: mocks.status,
      auth: { status: "authenticated" },
      models: [{ slug: "sonnet", name: "Sonnet", capabilities: null }],
    },
  ],
  settings: mocks.settings,
});
vi.mock("../../state/entities", () => ({ useEnvironmentServerConfig: () => config() }));
vi.mock("../../state/environments", () => ({
  useEnvironments: () => ({
    environments: [
      {
        environmentId: "laptop",
        label: "Laptop",
        connection: { phase: mocks.phase },
        serverConfig: {},
      },
    ],
  }),
}));
vi.mock("../../state/session", () => ({ useEnvironmentScopeDenied: () => mocks.writeDenied }));
vi.mock("../../state/agent-team-writer", () => ({
  useTeamSettings: (_id: string, settings: unknown) => ({ settings, pending: false }),
  writeTeamSettings: vi.fn(async () => ({ status: "saved" })),
}));
vi.mock("../../lib/uuid", () => ({ uuidv4: () => "new" }));

import { writeTeamSettings } from "../../state/agent-team-writer";
import { SettingsTeamRouteScreen } from "./SettingsTeamRouteScreen";
import { SettingsTeamsRouteScreen } from "./SettingsTeamsRouteScreen";

const lead = { instanceId: "claudeAgent", model: "sonnet" };
let root: Root;
let container: HTMLDivElement;

beforeEach(() => {
  Object.assign(mocks, {
    capabilities: { agentTeams: true },
    phase: "connected",
    writeDenied: false,
    locked: [],
    status: "ready",
    settings: {
      ...DEFAULT_SERVER_SETTINGS,
      defaultAgentTeamId: "mixed",
      agentTeams: {
        mixed: { name: "Mixed", lead, roles: {}, flow: "auto", maxParallel: 12 },
      },
    },
  });
  mocks.alert.mockClear();
  mocks.goBack.mockClear();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  container = document.createElement("div");
  root = createRoot(container);
});
afterEach(async () => {
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});

const render = (node: ReactNode) => act(async () => root.render(node));
const list = () => render(<SettingsTeamsRouteScreen />);
const editor = (teamId = "mixed") =>
  render(
    <SettingsTeamRouteScreen route={{ params: { environmentId: "laptop" as never, teamId } }} />,
  );
const button = (label: string) =>
  [...container.querySelectorAll("button")].find((entry) => entry.textContent?.includes(label));

describe("Teams settings", () => {
  it("names the server, each team and the default", async () => {
    await list();
    expect(container.textContent).toContain("Laptop");
    expect(button("Mixed")?.textContent).toContain("Default");
    expect(button("Add team")?.disabled).toBe(false);
  });

  it("hides teams on a server that predates them", async () => {
    mocks.capabilities = {};
    await list();
    expect(container.textContent).toContain("This server doesn't know teams yet.");
    expect(button("Mixed")).toBeUndefined();
  });

  it.each([
    ["offline", () => (mocks.phase = "offline"), "This server is offline."],
    ["without permission", () => (mocks.writeDenied = true), "can't change them"],
    ["under a policy", () => (mocks.locked = ["agentTeams"]), "Managed by Acme."],
  ])("is read-only %s", async (_case, arrange, reason) => {
    arrange();
    await list();
    expect(container.textContent).toContain(reason);
    expect(button("Add team")).toBeUndefined();
    await editor();
    expect(container.textContent).toContain(reason);
    expect(button("Duplicate")?.disabled).toBe(true);
    expect(button("Delete team")?.disabled).toBe(true);
    expect(container.querySelector("input")?.disabled).toBe(true);
  });

  it("asks to sign in before a team can be added", async () => {
    mocks.status = "error";
    await list();
    expect(button("Add team")?.disabled).toBe(true);
    expect(button("Add team")?.textContent).toContain("Sign in to a provider first.");
  });

  it("shows a stored value outside the choices", async () => {
    await editor();
    expect(container.textContent).toContain("12");
    expect(button("Duplicate")?.disabled).toBe(false);
  });

  it("says a team was deleted and goes back", async () => {
    await editor();
    expect(mocks.goBack).not.toHaveBeenCalled();
    mocks.settings = { ...DEFAULT_SERVER_SETTINGS, agentTeams: {} };
    await editor();
    await editor();
    expect(mocks.alert).toHaveBeenCalledExactlyOnceWith("This team was deleted.");
    expect(mocks.goBack).toHaveBeenCalledOnce();
  });

  const withResearch = (fallbacks: ReadonlyArray<string>) => {
    const model = (name: string) => ({ instanceId: "claudeAgent", model: name });
    mocks.settings = {
      ...DEFAULT_SERVER_SETTINGS,
      agentTeams: {
        mixed: {
          name: "Mixed",
          lead,
          roles: {
            research: { modelSelection: model("sonnet"), fallbacks: fallbacks.map(model) },
          },
          flow: "auto",
          maxParallel: 4,
        },
      },
    };
  };

  it("keeps one model per role on a server without backups", async () => {
    withResearch(["opus"]);
    await editor();
    expect(button("Add backup")).toBeUndefined();
    expect(container.textContent).not.toContain("opus");
    expect(container.textContent).not.toContain("moves to the next model");
    expect(button("Remove model")).toBeDefined();
  });

  it("lists a role's models in order and reorders them", async () => {
    mocks.capabilities = { agentTeams: true, agentTeamFallbacks: true };
    withResearch(["opus"]);
    await editor();
    expect(button("Sonnet First choice")).toBeDefined();
    expect(button("opus Backup")).toBeDefined();
    expect(button("Add backup")?.disabled).toBe(false);
    expect(button("Remove model")).toBeUndefined();

    await act(async () => button("Move opus up")?.click());
    const change = vi.mocked(writeTeamSettings).mock.calls.at(-1)![1];
    expect(change(mocks.settings as never)).toMatchObject({
      agentTeams: {
        mixed: {
          roles: { research: { modelSelection: { model: "opus" }, fallbacks: [lead] } },
        },
      },
    });
  });

  it("stops offering backups at eight", async () => {
    mocks.capabilities = { agentTeams: true, agentTeamFallbacks: true };
    withResearch(Array.from({ length: 8 }, (_, at) => `m${at}`));
    await editor();
    expect(button("Add backup")).toBeUndefined();
  });
});
