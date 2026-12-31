import * as NodeCrypto from "@effect/platform-node/NodeCrypto";
import * as NodeServices from "@effect/platform-node/NodeServices";
import {
  ProjectId,
  requiredScopesForServerSettingsPatch,
  type ServerSettings,
} from "@t3tools/contracts";
import { resolveProjectSettings } from "@t3tools/shared/projectSettings";
import { assert, it } from "@effect/vitest";
import * as Effect from "effect/Effect";
import * as FileSystem from "effect/FileSystem";
import * as Layer from "effect/Layer";

import * as ServerSecretStore from "./auth/ServerSecretStore.ts";
import * as ServerConfig from "./config.ts";
import * as SqlitePersistence from "./persistence/Sqlite.ts";
import * as ManagedPolicy from "./policy/ManagedPolicy.ts";
import * as ServerSettingsModule from "./serverSettings.ts";

const layerSettings = () =>
  ServerSettingsModule.layer.pipe(
    Layer.provide(ServerSecretStore.layer),
    Layer.provide(ManagedPolicy.layerTest()),
    Layer.provideMerge(Layer.fresh(SqlitePersistence.layerMemory)),
    Layer.provideMerge(
      Layer.fresh(ServerConfig.layerTest(process.cwd(), { prefix: "t3code-mcp-settings-test-" })),
    ),
  );

const readFile = Effect.gen(function* () {
  const { settingsPath } = yield* ServerConfig.ServerConfig;
  return yield* (yield* FileSystem.FileSystem).readFileString(settingsPath);
});

const writeFile = (contents: unknown) =>
  Effect.gen(function* () {
    const { settingsPath } = yield* ServerConfig.ServerConfig;
    yield* (yield* FileSystem.FileSystem).writeFileString(settingsPath, JSON.stringify(contents));
  });

const service = ServerSettingsModule.ServerSettingsService;

const forClient = (settings: ServerSettings) =>
  ServerSettingsModule.redactServerSettingsForClient(settings, { secretReferences: true });

const docs = (url: string, headers: ReadonlyArray<object>) => ({
  enabled: true,
  transport: { type: "http" as const, url, headers: headers as never },
});
const headerOf = (settings: ServerSettings, name = "docs") => {
  const transport = settings.mcpServers[name]?.transport;
  return transport?.type === "http" ? transport.headers[0] : undefined;
};
const typed = { name: "Authorization", value: "Bearer very-secret", sensitive: true };
const untouched = { name: "Authorization", value: "", sensitive: true, valueRedacted: true };

it.layer(Layer.mergeAll(NodeServices.layer, NodeCrypto.layer))("MCP server settings", (it) => {
  it.effect("keeps a secret out of the file and the client, and keeps it when sent back", () =>
    Effect.gen(function* () {
      const settings = yield* service;
      const saved = yield* settings.updateSettings({
        mcpServers: { docs: docs("https://one.example/mcp", [typed]) },
      });
      assert.equal(headerOf(saved)?.value, "Bearer very-secret");
      assert.notInclude(yield* readFile, "very-secret");
      assert.deepEqual(headerOf(forClient(saved)), untouched);

      const resent = yield* settings.updateSettings({
        mcpServers: { docs: docs("https://one.example/v2/mcp", [untouched]) },
      });
      assert.equal(headerOf(resent)?.value, "Bearer very-secret");

      const moved = yield* settings.updateSettings({
        mcpServers: { docs: docs("https://other.example/mcp", [untouched]) },
      });
      assert.equal(headerOf(moved)?.value, "");
      assert.isUndefined(headerOf(forClient(moved))?.valueRedacted);
      // Nor does it come back with the old address.
      const back = yield* settings.updateSettings({
        mcpServers: { docs: docs("https://one.example/mcp", [untouched]) },
      });
      assert.equal(headerOf(back)?.value, "");
    }).pipe(Effect.provide(layerSettings())),
  );

  it.effect("moves a secret with a rename and drops it with the server", () =>
    Effect.gen(function* () {
      const settings = yield* service;
      const url = "https://one.example/mcp";
      yield* settings.updateSettings({ mcpServers: { docs: docs(url, [typed]) } });
      const renamed = yield* settings.updateSettings({
        mcpServers: {
          docs: null,
          wiki: docs(url, [
            { ...untouched, storedAs: { server: "docs", variable: "Authorization" } },
          ]),
        },
      });
      assert.equal(headerOf(renamed, "wiki")?.value, "Bearer very-secret");
      yield* settings.updateSettings({ mcpServers: { wiki: null } });
      const again = yield* settings.updateSettings({
        mcpServers: { wiki: docs(url, [untouched]) },
      });
      assert.equal(headerOf(again, "wiki")?.value, "");
    }).pipe(Effect.provide(layerSettings())),
  );

  it.effect("merges a project's servers and skills over the environment's", () =>
    Effect.gen(function* () {
      const settings = yield* service;
      const projectId = ProjectId.make("project-1");
      const saved = yield* settings.updateSettings({
        mcpServers: {
          docs: docs("https://one.example/mcp", []),
          files: {
            enabled: true,
            transport: { type: "stdio", command: "files", args: [], env: [] },
          },
        },
        disabledSkills: ["Deploy", "review"],
        projectSettingsOverrides: {
          [projectId]: {
            mcpServers: {
              files: { enabled: false },
              local: {
                enabled: true,
                transport: {
                  type: "stdio",
                  command: "local",
                  args: [],
                  env: [{ name: "KEY", value: "project-secret", sensitive: true }],
                },
              },
            },
            disabledSkills: { deploy: true, lint: false },
          },
        },
      });
      assert.notInclude(yield* readFile, "project-secret");
      const project = resolveProjectSettings(saved, projectId).settings;
      assert.deepEqual(Object.keys(project.mcpServers).toSorted(), ["docs", "files", "local"]);
      assert.isFalse(project.mcpServers.files!.enabled);
      assert.deepEqual(project.disabledSkills, ["lint", "review"]);
      const local = project.mcpServers.local!.transport;
      assert.equal(local.type === "stdio" ? local.env[0]?.value : "", "project-secret");
    }).pipe(Effect.provide(layerSettings())),
  );

  it.effect("skips a bad entry without losing other settings, and writes it back", () =>
    Effect.gen(function* () {
      const bad = { transport: { type: "carrier-pigeon" } };
      yield* writeFile({
        defaultRuntimeMode: "approval-required",
        mcpServers: { good: { command: "good" }, odd: bad, "t3-code": { command: "mine" } },
        projectSettingsOverrides: {
          "project-1": { defaultAutoPull: true, mcpServers: { odd: bad } },
        },
      });
      const settings = yield* service;
      const read = yield* settings.getSettings;
      assert.equal(read.defaultRuntimeMode, "approval-required");
      assert.deepEqual(Object.keys(read.mcpServers), ["good"]);
      assert.isTrue(read.projectSettingsOverrides[ProjectId.make("project-1")]?.defaultAutoPull);

      yield* settings.updateSettings({ addProjectBaseDirectory: "~/code" });
      const file = JSON.parse(yield* readFile);
      assert.deepEqual(file.mcpServers.odd, bad);
      assert.deepEqual(file.mcpServers["t3-code"], { command: "mine" });
      assert.deepEqual(file.projectSettingsOverrides["project-1"].mcpServers.odd, bad);
      assert.equal(file.mcpServers.good.transport.command, "good");
    }).pipe(Effect.provide(layerSettings())),
  );

  it.effect("keeps a value of the wrong shape altogether", () =>
    Effect.gen(function* () {
      yield* writeFile({
        mcpServers: ["not a map"],
        disabledSkills: "deploy",
        ghqCloneLayout: true,
      });
      const settings = yield* service;
      const read = yield* settings.getSettings;
      assert.isTrue(read.ghqCloneLayout);
      assert.deepEqual(read.mcpServers, {});
      assert.deepEqual(read.disabledSkills, []);
      yield* settings.updateSettings({ addProjectBaseDirectory: "~/code" });
      const file = JSON.parse(yield* readFile);
      assert.deepEqual(file.mcpServers, ["not a map"]);
      assert.equal(file.disabledSkills, "deploy");
    }).pipe(Effect.provide(layerSettings())),
  );

  it.effect("moves a pasted server's values into the secret store and keeps it off", () =>
    Effect.gen(function* () {
      yield* writeFile({
        mcpServers: { pasted: { command: "npx", env: { TOKEN: "pasted-secret" }, disabled: true } },
      });
      const settings = yield* service;
      const read = yield* settings.getSettings;
      assert.isFalse(read.mcpServers.pasted?.enabled);
      const transport = read.mcpServers.pasted!.transport;
      assert.equal(transport.type === "stdio" ? transport.env[0]?.value : "", "pasted-secret");
      assert.notInclude(yield* readFile, "pasted-secret");
    }).pipe(Effect.provide(layerSettings())),
  );

  it.effect("writes neither key when nothing is configured", () =>
    Effect.gen(function* () {
      const settings = yield* service;
      yield* settings.updateSettings({ addProjectBaseDirectory: "~/code" });
      assert.notInclude(yield* readFile, "mcpServers");
      assert.notInclude(yield* readFile, "disabledSkills");
    }).pipe(Effect.provide(layerSettings())),
  );

  it("asks for provider and orchestration scopes to write a server", () => {
    const both = ["providers:manage", "orchestration:operate"];
    assert.includeMembers(
      [...requiredScopesForServerSettingsPatch({ mcpServers: { docs: null } })],
      both,
    );
    const projectId = ProjectId.make("project-1");
    assert.includeMembers(
      [
        ...requiredScopesForServerSettingsPatch({
          projectSettingsOverrides: {
            [projectId]: {
              mcpServers: {
                docs: {
                  enabled: true,
                  transport: { type: "stdio", command: "x", args: [], env: [] },
                },
              },
            },
          },
        }),
      ],
      both,
    );
    for (const patch of [
      { disabledSkills: ["deploy"] },
      { projectSettingsOverrides: { [projectId]: { mcpServers: { docs: { enabled: false } } } } },
    ]) {
      assert.notInclude([...requiredScopesForServerSettingsPatch(patch)], "providers:manage");
    }
  });
});
