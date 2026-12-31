import {
  DEFAULT_SERVER_SETTINGS,
  EnvironmentId,
  ProjectId,
  ProviderInstanceId,
  type ServerSettings,
  ThreadId,
} from "@t3tools/contracts";
import type { McpProviderSessionConfig } from "@t3tools/provider-core/server/mcpSession";
import { describe, expect, it } from "@effect/vitest";

import { claudeMcpQueryOverrides } from "../orchestration-v2/Adapters/ClaudeAdapterV2.ts";
import { resolveAgentTools } from "./resolveAgentTools.ts";

const projectId = ProjectId.make("project-1");
const stdio = (command: string, env: ReadonlyArray<{ name: string; value: string }> = []) => ({
  type: "stdio" as const,
  command,
  args: ["--serve"],
  env: env.map((variable) => ({ ...variable, sensitive: true })),
});

const session: McpProviderSessionConfig = {
  environmentId: EnvironmentId.make("environment-1"),
  threadId: ThreadId.make("thread-1"),
  providerSessionId: "session-1",
  providerInstanceId: ProviderInstanceId.make("claudeAgent"),
  endpoint: "http://127.0.0.1:1/mcp",
  authorizationHeader: "Bearer token",
  browserToolsAvailable: false,
};

const settings: ServerSettings = {
  ...DEFAULT_SERVER_SETTINGS,
  mcpServers: {
    files: { enabled: true, transport: stdio("files", [{ name: "KEY", value: "secret" }]) },
    off: { enabled: false, transport: stdio("off") },
    docs: { enabled: true, transport: { type: "http", url: "https://docs.example", headers: [] } },
  },
  disabledSkills: ["deploy"],
};

describe("resolveAgentTools", () => {
  it("is empty when nothing is configured", () => {
    expect(resolveAgentTools(DEFAULT_SERVER_SETTINGS, projectId)).toEqual({
      servers: [],
      disabledSkills: [],
      fingerprint: "",
    });
  });

  it("drops servers that are off and applies the project's switches", () => {
    const tools = resolveAgentTools(
      {
        ...settings,
        projectSettingsOverrides: {
          [projectId]: { mcpServers: { docs: { enabled: false } } },
        },
      },
      projectId,
    );
    expect(tools.servers.map((server) => server.name)).toEqual(["files"]);
    expect(tools.disabledSkills).toEqual(["deploy"]);
    expect(tools.fingerprint).not.toBe("");
  });
});

describe("providers", () => {
  const withTools = { ...session, tools: resolveAgentTools(settings, projectId) };

  it("start as before without tools", () => {
    const overrides = claudeMcpQueryOverrides({ mcpSession: session, readOnlySandbox: false });
    expect(Object.keys(overrides.mcpServers ?? {})).toEqual(["t3-code"]);
    expect(overrides).not.toHaveProperty("sdkSettings");
  });

  it("give Claude the servers and hidden skills without pre-approving them", () => {
    const overrides = claudeMcpQueryOverrides({ mcpSession: withTools, readOnlySandbox: false });
    expect(overrides.mcpServers?.files).toEqual({
      type: "stdio",
      command: "files",
      args: ["--serve"],
      env: { KEY: "secret" },
    });
    expect(overrides.mcpServers?.docs).toEqual({
      type: "http",
      url: "https://docs.example",
      headers: {},
    });
    expect(overrides.sdkSettings).toEqual({ skillOverrides: { deploy: "off" } });
    expect(overrides.allowedTools?.some((tool) => tool.startsWith("mcp__files"))).toBe(false);
  });
});
