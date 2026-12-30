/**
 * The user's own tools for agents: MCP servers added to every session, and skills hidden from
 * them. Both are settings, with per-project overrides. Names on the wire match T3 Code.
 */
import * as Effect from "effect/Effect";
import * as Option from "effect/Option";
import * as Predicate from "effect/Predicate";
import * as Schema from "effect/Schema";
import * as SchemaTransformation from "effect/SchemaTransformation";

import { TrimmedNonEmptyString, TrimmedString } from "./baseSchemas.ts";

/** Providers build tool names and config keys from this. `t3-code` is our own server. */
export const McpServerName = Schema.String.check(
  Schema.isPattern(/^(?!t3-code(?:-direct)?$)[a-z][a-z0-9_-]*$/),
  Schema.isMaxLength(48),
);
export type McpServerName = typeof McpServerName.Type;

/** One env variable or header. A sensitive value lives in the secret store. */
export const McpServerVariable = Schema.Struct({
  name: TrimmedNonEmptyString,
  value: Schema.String.pipe(Schema.withDecodingDefault(Effect.succeed(""))),
  sensitive: Schema.Boolean.pipe(Schema.withDecodingDefault(Effect.succeed(false))),
  /** Set by the server: a value is stored. Send it back with an empty value to keep it. */
  valueRedacted: Schema.optionalKey(Schema.Boolean),
  /** On write, keep the value stored under another server or variable name. */
  storedAs: Schema.optionalKey(
    Schema.Struct({ server: McpServerName, variable: TrimmedNonEmptyString }),
  ),
});
export type McpServerVariable = typeof McpServerVariable.Type;

const Variables = Schema.Array(McpServerVariable).pipe(
  Schema.withDecodingDefault(Effect.succeed([])),
);

export const McpStdioTransport = Schema.Struct({
  type: Schema.Literal("stdio"),
  command: TrimmedNonEmptyString,
  args: Schema.Array(Schema.String).pipe(Schema.withDecodingDefault(Effect.succeed([]))),
  env: Variables,
});
export type McpStdioTransport = typeof McpStdioTransport.Type;

export const McpHttpTransport = Schema.Struct({
  type: Schema.Literal("http"),
  url: TrimmedString.check(Schema.isPattern(/^https?:\/\/\S+$/i)),
  headers: Variables,
});
export type McpHttpTransport = typeof McpHttpTransport.Type;

export const McpServerTransport = Schema.Union([McpStdioTransport, McpHttpTransport]);
export type McpServerTransport = typeof McpServerTransport.Type;

export const McpServerConfig = Schema.Struct({
  enabled: Schema.Boolean.pipe(Schema.withDecodingDefault(Effect.succeed(true))),
  transport: McpServerTransport,
});
export type McpServerConfig = typeof McpServerConfig.Type;

/**
 * One server in a project's overrides. With a transport it adds a server to the project, or
 * replaces the environment's of the same name. Without one it only switches that one on or off.
 */
export const McpServerProjectOverride = Schema.Struct({
  enabled: Schema.Boolean.pipe(Schema.withDecodingDefault(Effect.succeed(true))),
  transport: Schema.optionalKey(McpServerTransport),
});
export type McpServerProjectOverride = typeof McpServerProjectOverride.Type;

/**
 * A record that drops the entries it cannot read, so one bad or newer server written into
 * settings.json does not take the whole file with it. The server writes dropped entries back.
 */
const lenientRecord = <Value extends Schema.Top>(key: Schema.Record.Key, value: Value) => {
  const isKey = Schema.is(key);
  const decodeValue = Schema.decodeUnknownOption(value as never);
  const record = Schema.Record(key, value);
  return Schema.Unknown.pipe(
    Schema.decodeTo(
      record,
      SchemaTransformation.transform({
        decode: (raw: unknown) =>
          Object.fromEntries(
            Object.entries(Predicate.isObject(raw) ? raw : {}).filter(
              ([name, entry]) => isKey(name) && Option.isSome(decodeValue(entry)),
            ),
          ) as (typeof record)["Encoded"],
        encode: (entries) => entries as unknown,
      }),
    ),
    // The generic record loses that it needs no services to decode.
  ) as unknown as Schema.Codec<Readonly<Record<string, Value["Type"]>>, unknown>;
};

export const McpServers = Schema.Record(McpServerName, McpServerConfig);
export type McpServers = typeof McpServers.Type;
export const McpServerProjectOverrides = Schema.Record(McpServerName, McpServerProjectOverride);
export type McpServerProjectOverrides = typeof McpServerProjectOverrides.Type;

export const StoredMcpServers = lenientRecord(McpServerName, McpServerConfig);
export const StoredMcpServerProjectOverrides = lenientRecord(
  McpServerName,
  McpServerProjectOverride,
);

const isMcpServerName = Schema.is(McpServerName);
const decodeConfig = Schema.decodeUnknownOption(McpServerConfig);
const decodeOverride = Schema.decodeUnknownOption(McpServerProjectOverride);
/** Whether a raw entry from settings.json is one this build reads. */
export const isReadableMcpServer = (
  name: string,
  entry: unknown,
  scope: "environment" | "project",
) =>
  isMcpServerName(name) &&
  Option.isSome(scope === "environment" ? decodeConfig(entry) : decodeOverride(entry));

/**
 * Skills switched off, by the name agents invoke them with. A name rather than a path: one skill
 * is reached through several folders and a provider only sees one of them.
 */
export const DisabledSkills = Schema.Unknown.pipe(
  Schema.decodeTo(
    Schema.Array(TrimmedNonEmptyString),
    SchemaTransformation.transform({
      decode: (raw: unknown): ReadonlyArray<string> =>
        Array.isArray(raw)
          ? raw.filter((name): name is string => typeof name === "string" && name.trim() !== "")
          : [],
      encode: (names) => names as unknown,
    }),
  ),
);

/** A project's own skill switches: false hides a skill, true brings back one the environment hid. */
export const DisabledSkillsProjectOverride = lenientRecord(TrimmedNonEmptyString, Schema.Boolean);

/** An MCP server as a provider session receives it: secrets filled in, enabled only. */
export interface ResolvedMcpServer {
  readonly name: McpServerName;
  readonly transport: McpServerTransport;
}

/** Variables as a provider takes them; a stored value that could not be read is left out. */
export function mcpServerVariableRecord(
  variables: ReadonlyArray<McpServerVariable>,
): Record<string, string> {
  return Object.fromEntries(
    variables.flatMap((variable) =>
      variable.valueRedacted && variable.value === "" ? [] : [[variable.name, variable.value]],
    ),
  );
}
