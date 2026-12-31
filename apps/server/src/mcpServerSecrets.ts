/**
 * Sensitive MCP server variables live in the secret store, never in settings.json or on the
 * wire, where they are `{value: "", valueRedacted: true}`; sending that back keeps the secret.
 * Servers sit in the environment's `mcpServers` and in each project's entry.
 */
import type {
  McpServerConfig,
  McpServerProjectOverride,
  McpServerVariable,
  ProjectSettingsOverrides,
  ServerSettings,
} from "@t3tools/contracts";

type ServerEntry = McpServerConfig | McpServerProjectOverride;

interface VariableSite {
  /** Null for the environment's servers. */
  readonly projectId: string | null;
  readonly server: string;
  /** The HTTP server's origin, where its headers are sent; null for a command server. */
  readonly origin: string | null;
  readonly kind: "env" | "header";
  readonly variable: McpServerVariable;
}

const encode = (value: string) => Buffer.from(value, "utf8").toString("base64url");

function secretName(site: Omit<VariableSite, "origin" | "variable">, variable: string): string {
  const owner = site.projectId === null ? "env" : `project-${encode(site.projectId)}`;
  return `mcp-${owner}-${encode(site.server)}-${site.kind}-${encode(variable)}`;
}

const siteSecretName = (site: VariableSite) => secretName(site, site.variable.name);

function originOf(url: string): string {
  return URL.canParse(url) ? new URL(url).origin : url;
}

/** Rebuild every server in `settings` with `map` applied to each variable. */
function mapVariables(
  settings: ServerSettings,
  map: (site: VariableSite) => McpServerVariable,
): ServerSettings {
  const mapEntry = <Entry extends ServerEntry>(
    projectId: string | null,
    server: string,
    entry: Entry,
  ): Entry => {
    const transport = entry.transport;
    if (transport === undefined) return entry;
    if (transport.type === "stdio") {
      if (transport.env.length === 0) return entry;
      const env = transport.env.map((variable) =>
        map({ projectId, server, origin: null, kind: "env", variable }),
      );
      return { ...entry, transport: { ...transport, env } };
    }
    if (transport.headers.length === 0) return entry;
    const origin = originOf(transport.url);
    const headers = transport.headers.map((variable) =>
      map({ projectId, server, origin, kind: "header", variable }),
    );
    return { ...entry, transport: { ...transport, headers } };
  };
  const mapServers = <Entry extends ServerEntry>(
    projectId: string | null,
    servers: Readonly<Record<string, Entry>>,
  ): Record<string, Entry> =>
    Object.fromEntries(
      Object.entries(servers).map(([server, entry]) => [
        server,
        mapEntry(projectId, server, entry),
      ]),
    );
  return {
    ...settings,
    mcpServers: mapServers(null, settings.mcpServers),
    projectSettingsOverrides: Object.fromEntries(
      Object.entries(settings.projectSettingsOverrides).map(([id, overrides]) => [
        id,
        overrides.mcpServers === undefined
          ? overrides
          : ({
              ...overrides,
              mcpServers: mapServers(id, overrides.mcpServers),
            } satisfies ProjectSettingsOverrides),
      ]),
    ) as ServerSettings["projectSettingsOverrides"],
  };
}

function variableSites(settings: ServerSettings): ReadonlyArray<VariableSite> {
  const sites: VariableSite[] = [];
  mapVariables(settings, (site) => {
    sites.push(site);
    return site.variable;
  });
  return sites;
}

/** What a client sees: sensitive values blanked, with a flag that one is stored. */
export function redactMcpServerSecrets(settings: ServerSettings): ServerSettings {
  return mapVariables(settings, ({ variable }) => {
    if (!variable.sensitive) {
      const { valueRedacted: _omit, ...rest } = variable;
      return rest;
    }
    return {
      ...variable,
      value: "",
      ...(variable.value.length > 0 || variable.valueRedacted ? { valueRedacted: true } : {}),
    };
  });
}

export type McpSecretChange =
  | { readonly kind: "write"; readonly secretName: string; readonly value: string }
  | { readonly kind: "copy"; readonly secretName: string; readonly from: string }
  | { readonly kind: "remove"; readonly secretName: string };

/**
 * A redacted variable keeps its secret (moved when `storedAs` names a rename); a typed value
 * replaces it; empty or non-sensitive removes it. A kept header is dropped when the URL moved
 * to another origin, so a new host is never sent the old one's credential.
 */
export function planMcpServerSecrets(
  current: ServerSettings,
  next: ServerSettings,
): { readonly settings: ServerSettings; readonly changes: ReadonlyArray<McpSecretChange> } {
  const stored = new Map<string, VariableSite>();
  for (const site of variableSites(current)) {
    if (site.variable.sensitive) stored.set(siteSecretName(site), site);
  }
  const changes: McpSecretChange[] = [];
  const kept = new Set<string>();
  const settings = mapVariables(next, (site) => {
    const name = siteSecretName(site);
    const { valueRedacted, storedAs, ...plain } = site.variable;
    if (!plain.sensitive) return plain;
    const redacted = { ...plain, value: "", valueRedacted: true };
    if (plain.value.length > 0) {
      kept.add(name);
      changes.push({ kind: "write", secretName: name, value: plain.value });
      return redacted;
    }
    if (!valueRedacted) return plain;
    const from =
      storedAs === undefined
        ? name
        : secretName({ ...site, server: storedAs.server }, storedAs.variable);
    const previous = stored.get(from);
    if (previous === undefined || previous.origin !== site.origin) return plain;
    kept.add(name);
    if (!previous.variable.valueRedacted && previous.variable.value.length > 0) {
      changes.push({ kind: "write", secretName: name, value: previous.variable.value });
    } else if (from !== name) {
      changes.push({ kind: "copy", secretName: name, from });
    }
    return redacted;
  });
  for (const name of stored.keys()) {
    if (!kept.has(name)) changes.push({ kind: "remove", secretName: name });
  }
  return { settings, changes };
}

/**
 * Each redacted variable with no stored secret shown as empty, with its `server variable`. A
 * server renamed by hand in settings.json leaves its secrets under the old name.
 */
export function forgetMissingMcpServerSecrets(
  settings: ServerSettings,
  stored: ReadonlySet<string>,
): { readonly settings: ServerSettings; readonly missing: ReadonlyArray<string> } {
  const missing: string[] = [];
  const next = mapVariables(settings, (site) => {
    const { valueRedacted, ...rest } = site.variable;
    // A value typed into the file is kept as written.
    if (
      !rest.sensitive ||
      !valueRedacted ||
      rest.value !== "" ||
      stored.has(siteSecretName(site))
    ) {
      return site.variable;
    }
    missing.push(`${site.server} ${rest.name}`);
    return { ...rest, value: "" };
  });
  return { settings: missing.length === 0 ? settings : next, missing };
}

const needsSecret = (variable: McpServerVariable) =>
  variable.sensitive && variable.valueRedacted === true && variable.value === "";

/** The secret names whose values `materializeMcpServerSecrets` needs. */
export function mcpServerSecretNames(settings: ServerSettings): ReadonlyArray<string> {
  return variableSites(settings)
    .filter((site) => needsSecret(site.variable))
    .map(siteSecretName);
}

/** Settings with stored secret values filled in, for server-side use. */
export function materializeMcpServerSecrets(
  settings: ServerSettings,
  secrets: ReadonlyMap<string, string>,
): ServerSettings {
  if (secrets.size === 0) return settings;
  // A value typed into the file wins over a stored one.
  return mapVariables(settings, (site) =>
    needsSecret(site.variable)
      ? { ...site.variable, value: secrets.get(siteSecretName(site)) ?? "" }
      : site.variable,
  );
}
