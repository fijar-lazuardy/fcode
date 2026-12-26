import {
  DEFAULT_SERVER_SETTINGS,
  ProviderDriverKind,
  ProviderInstanceId,
  type ServerConfig,
} from "@t3tools/contracts";
import { describe, expect, it, vi } from "vite-plus/test";

vi.mock("react-native", () => ({ Platform: { OS: "android" } }));

import { newTeamLead, readOnlyNotEnforced, teamModel, teamServerState } from "./agentTeamSettings";

const provider = (patch: Record<string, unknown> = {}) => ({
  instanceId: "claudeAgent",
  driver: "claudeAgent",
  enabled: true,
  installed: true,
  status: "ready",
  auth: { status: "authenticated" },
  models: [{ slug: "sonnet", name: "Sonnet", isDefault: true, capabilities: null }],
  ...patch,
});

const config = (patch: Record<string, unknown> = {}) =>
  ({
    environment: { capabilities: { agentTeams: true } },
    providers: [provider()],
    settings: DEFAULT_SERVER_SETTINGS,
    ...patch,
  }) as unknown as ServerConfig;

const sonnet = { instanceId: ProviderInstanceId.make("claudeAgent"), model: "sonnet" };

describe("teamServerState", () => {
  const state = (patch: Partial<Parameters<typeof teamServerState>[0]> = {}) =>
    teamServerState({ config: config(), connected: true, writeDenied: false, ...patch });

  it("can change on a connected server with permission", () => {
    expect(state()).toEqual({
      supported: true,
      readOnlyReason: null,
      defaultLockedReason: null,
    });
  });

  it("is unsupported on a server without teams", () => {
    expect(state({ config: config({ environment: { capabilities: {} } }) }).supported).toBe(false);
  });

  it("says why it can only be read", () => {
    expect(state({ connected: false }).readOnlyReason).toMatch(/offline/);
    expect(state({ writeDenied: true }).readOnlyReason).toMatch(/can't change them/);
    const locked = (setting: string) =>
      state({
        config: config({
          managedPolicy: { organization: "Acme", lockedSettings: [setting] },
        }),
      });
    expect(locked("agentTeams").readOnlyReason).toBe("Managed by Acme.");
    expect(locked("defaultAgentTeamId")).toMatchObject({
      readOnlyReason: null,
      defaultLockedReason: "Managed by Acme.",
    });
  });
});

describe("team models", () => {
  it("leads a new team with the server's default, else a usable provider's", () => {
    expect(newTeamLead(config())).toEqual(sonnet);
    const gone = { instanceId: ProviderInstanceId.make("gone"), model: "old" };
    expect(
      newTeamLead(
        config({ settings: { ...DEFAULT_SERVER_SETTINGS, defaultModelSelection: gone } }),
      ),
    ).toEqual(gone);
    expect(newTeamLead(config({ providers: [provider({ status: "error" })] }))).toBeNull();
  });

  it("shows a model that can't run instead of replacing it", () => {
    expect(teamModel(config(), sonnet)).toMatchObject({ name: "Sonnet", unavailable: false });
    expect(teamModel(config(), { ...sonnet, model: "old" })).toMatchObject({
      name: "old",
      unavailable: true,
    });
    expect(teamModel(config({ providers: [provider({ enabled: false })] }), sonnet)).toMatchObject({
      name: "Sonnet",
      unavailable: true,
    });
  });

  it("warns only for a role that must not write on a driver that may", () => {
    const grok = ProviderDriverKind.make("grok");
    expect(readOnlyNotEnforced("review", grok)).toBe(true);
    expect(readOnlyNotEnforced("implementation", grok)).toBe(false);
    expect(readOnlyNotEnforced("review", ProviderDriverKind.make("codex"))).toBe(false);
  });
});
