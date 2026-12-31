import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";

import { afterEach, expect, it, vi } from "vite-plus/test";

// Keep config parsing independent of local env files and build credentials.
vi.mock("../../scripts/lib/public-config.ts", () => ({
  loadRepoEnv: () => ({
    APP_VARIANT: process.env.APP_VARIANT,
    T3CODE_ANDROID_GOOGLE_SERVICES_FILE: process.env.T3CODE_ANDROID_GOOGLE_SERVICES_FILE,
  }),
}));

afterEach(() => {
  vi.unstubAllEnvs();
});

async function loadConfig(variant: string | undefined) {
  vi.resetModules();
  vi.stubEnv("APP_VARIANT", variant);
  return (await import("./app.config.ts")).default;
}

it.each(["prod", ""])("rejects APP_VARIANT=%j before selecting production IDs", async (value) => {
  await expect(loadConfig(value)).rejects.toThrow(
    "APP_VARIANT must be development, preview, or production.",
  );
});

it.each([
  [undefined, "dev.lazu.lokal.mobile", ["lokal", "fcode"]],
  ["development", "dev.lazu.lokal.mobile.dev", ["lokal-dev", "fcode-dev"]],
  ["preview", "dev.lazu.lokal.mobile.preview", ["lokal-preview", "fcode-preview"]],
  ["production", "dev.lazu.lokal.mobile", ["lokal", "fcode"]],
])(
  "keeps the iOS and Android identifiers for APP_VARIANT=%j",
  async (value, identifier, schemes) => {
    const config = await loadConfig(value);
    expect(config.ios?.bundleIdentifier).toBe(identifier);
    expect(config.android?.package).toBe(identifier);
    expect(config.scheme).toEqual(schemes);
    // No web host is ours to claim.
    expect(config.ios?.associatedDomains).toBeUndefined();
    expect(config.android?.intentFilters).toBeUndefined();
  },
);

function firebaseFile(packageName: string) {
  const file = NodePath.join(
    NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "lokal-config-")),
    "google-services.json",
  );
  NodeFS.writeFileSync(
    file,
    JSON.stringify({
      client: [{ client_info: { android_client_info: { package_name: packageName } } }],
    }),
  );
  return file;
}

it("uses a Firebase file that lists the variant's package", async () => {
  const file = firebaseFile("dev.lazu.lokal.mobile");
  vi.stubEnv("T3CODE_ANDROID_GOOGLE_SERVICES_FILE", file);
  expect((await loadConfig("production")).android?.googleServicesFile).toBe(file);
});

it.each([
  ["another package", () => firebaseFile("dev.lazu.lokal.mobile.preview")],
  ["no file", () => "/nonexistent/google-services.json"],
])("warns and builds without notifications for %s", async (_name, file) => {
  const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.stubEnv("T3CODE_ANDROID_GOOGLE_SERVICES_FILE", file());
  expect((await loadConfig("production")).android?.googleServicesFile).toBeUndefined();
  expect(warn).toHaveBeenCalledWith(expect.stringContaining("Building without notifications"));
  warn.mockRestore();
});
