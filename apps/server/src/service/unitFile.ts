// @effect-diagnostics nodeBuiltinImport:off -- isIP is a pure parser.
import * as NodeNet from "node:net";

import { formatHostForUrl, isWildcardHost } from "@t3tools/shared/hostClassification";

/** The same text as packaging/lokal.service, which `unitFile.test.ts` checks. */
export const UNIT_TEMPLATE = `# Lokal server as a systemd user service. \`lokal service install\` writes this
# unit for this machine, and \`lokal service set\` changes its address.
# By hand:
#   loginctl enable-linger $USER
#   cp packaging/lokal.service ~/.config/systemd/user/   # then edit ExecStart below
#   systemctl --user enable --now lokal
#   lokal pair   # once per client
#
# ExecStart holds this machine's repo path, the server's Tailscale IP
# (\`tailscale ip -4\`), and a free port. Pass them as flags, not T3CODE_* env vars,
# which every agent and dev server started by Lokal would inherit.

[Unit]
Description=Lokal server

[Service]
# Binding fails until tailscaled has the address; Restart retries it.
ExecStart=%h/.local/share/fnm/aliases/default/bin/node %h/lokal/apps/server/dist/bin.mjs serve --base-dir %h/.lokal --host 100.64.0.1 --port 13780
WorkingDirectory=%h
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`;

interface Word {
  readonly value: string;
  readonly start: number;
  readonly end: number;
}

interface Entry {
  readonly section: string;
  readonly key: string;
  readonly valueStart: number;
  readonly end: number;
}

/** `Key=value` lines with their section; a trailing backslash continues a line. */
function unitEntries(text: string): ReadonlyArray<Entry> {
  const entries: Array<Entry> = [];
  let section = "";
  let offset = 0;
  const lineEnd = (from: number) => {
    const newline = text.indexOf("\n", from);
    return newline === -1 ? text.length : newline;
  };
  while (offset < text.length) {
    let end = lineEnd(offset);
    const line = text.slice(offset, end);
    const header = /^\s*\[(.+)\]\s*$/.exec(line);
    const assignment = /^\s*([A-Za-z][\w-]*)\s*=/.exec(line);
    if (header) section = header[1]!;
    else if (!/^\s*[#;]/.test(line)) {
      let last = line;
      // systemd skips comment lines inside a continued value.
      while (end < text.length && (/\\\r?$/.test(last) || /^\s*[#;]/.test(last))) {
        const next = lineEnd(end + 1);
        last = text.slice(end + 1, next);
        end = next;
      }
      if (assignment) {
        entries.push({
          section,
          key: assignment[1]!,
          valueStart: offset + assignment[0].length,
          end,
        });
      }
    }
    offset = end + 1;
  }
  return entries;
}

/** Splits a command line by systemd's quoting rules, keeping where each word sits. */
function splitWords(text: string, from = 0, to = text.length): ReadonlyArray<Word> {
  const words: Array<Word> = [];
  let index = from;
  const continuation = () => /^\\\r?\n/.exec(text.slice(index, index + 3))?.[0].length ?? 0;
  // systemd drops comment lines inside a continued value, whatever they hold.
  const nextLine = (length: number) => {
    index += length;
    let comment;
    while ((comment = /^[ \t]*[#;][^\n]*\n?/.exec(text.slice(index, to))))
      index += comment[0].length;
  };
  while (index < to) {
    const char = text[index]!;
    if (char === "\n") {
      nextLine(1);
      continue;
    }
    if (/\s/.test(char)) {
      index += 1;
      continue;
    }
    if (continuation() > 0) {
      nextLine(continuation());
      continue;
    }
    const start = index;
    let value = "";
    let quote: string | undefined;
    while (index < to) {
      const current = text[index]!;
      if (quote === undefined && (/\s/.test(current) || continuation() > 0)) break;
      if (continuation() > 0) {
        value += " ";
        nextLine(continuation());
        continue;
      }
      if (current === "\\" && index + 1 < to) {
        value += text[index + 1];
        index += 2;
        continue;
      }
      if (current === quote) quote = undefined;
      else if (quote === undefined && (current === '"' || current === "'")) quote = current;
      else value += current;
      index += 1;
    }
    words.push({ value, start, end: index });
  }
  return words;
}

/** The command in effect: the last `ExecStart=`, where an empty one clears earlier ones. */
function execStartWords(text: string): ReadonlyArray<Word> {
  let words: ReadonlyArray<Word> = [];
  for (const entry of unitEntries(text)) {
    if (entry.section !== "Service" || entry.key !== "ExecStart") continue;
    words = splitWords(text, entry.valueStart, entry.end);
  }
  return words;
}

export const setsExecStart = (text: string) =>
  unitEntries(text).some((entry) => entry.section === "Service" && entry.key === "ExecStart");

const expandSpecifiers = (value: string, home: string) =>
  value.replace(/%([%h])/g, (_, specifier) => (specifier === "h" ? home : "%"));

/** `NAME=value` assignments, from `Environment=` lines or `systemctl show -p Environment`. */
export function parseAssignments(text: string): ReadonlyMap<string, string> {
  return new Map(
    splitWords(text).flatMap(({ value }) => {
      const split = value.indexOf("=");
      return split > 0 ? [[value.slice(0, split), value.slice(split + 1)] as const] : [];
    }),
  );
}

export interface UnitSettings {
  readonly host: string | undefined;
  readonly port: string | undefined;
  readonly baseDir: string | undefined;
  /** Every word of the command. */
  readonly command: ReadonlyArray<string>;
  /** The words before `serve`: what runs. Empty when there is no `serve`. */
  readonly program: ReadonlyArray<string>;
  readonly environment: ReadonlyMap<string, string>;
}

const serveIndex = (words: ReadonlyArray<Word>) =>
  words.findIndex((word) => word.value === "serve" || word.value === "start");

function flagValues(words: ReadonlyArray<Word>, flag: string) {
  return words.flatMap((word, index) => {
    if (word.value.startsWith(`${flag}=`)) {
      return [{ word, value: word.value.slice(flag.length + 1), inline: true }];
    }
    const next = words[index + 1];
    return word.value === flag && next !== undefined
      ? [{ word: next, value: next.value, inline: false }]
      : [];
  });
}

export function readUnitSettings(text: string, home: string): UnitSettings {
  const words = execStartWords(text);
  const flag = (name: string) => {
    const value = flagValues(words, name).at(-1)?.value;
    return value === undefined ? undefined : expandSpecifiers(value, home);
  };
  const environment = new Map<string, string>();
  for (const entry of unitEntries(text)) {
    if (entry.section !== "Service" || entry.key !== "Environment") continue;
    for (const [name, value] of parseAssignments(text.slice(entry.valueStart, entry.end))) {
      environment.set(name, expandSpecifiers(value, home));
    }
  }
  const command = words.map((word, index) =>
    expandSpecifiers(index === 0 ? word.value.replace(/^[-@+!:]+/, "") : word.value, home),
  );
  return {
    host: flag("--host"),
    port: flag("--port"),
    baseDir: flag("--base-dir"),
    command,
    program: command.slice(0, Math.max(serveIndex(words), 0)),
    environment,
  };
}

/** A word of `ExecStart=` that systemd reads back as exactly `value`. */
function quoteUnitWord(value: string): string {
  if (/^[\w@+=:,./-]+$/.test(value)) return value;
  const escaped = value
    .replaceAll("\\", "\\\\")
    .replaceAll('"', '\\"')
    .replaceAll("%", "%%")
    .replaceAll("$", "$$$$");
  return `"${escaped}"`;
}

export interface UnitChanges {
  readonly program?: ReadonlyArray<string> | undefined;
  readonly host?: string | undefined;
  readonly port?: number | undefined;
  readonly baseDir?: string | undefined;
}

/**
 * Rewrites the named parts of `ExecStart=` and nothing else. Undefined when the unit has no
 * `serve` command, such as one that runs a wrapper script.
 */
export function rewriteUnit(text: string, changes: UnitChanges): string | undefined {
  const words = execStartWords(text);
  const serve = serveIndex(words);
  if (serve < 1) return undefined;
  const edits: Array<{ start: number; end: number; text: string }> = [];
  if (changes.program !== undefined) {
    const next = changes.program.map(quoteUnitWord);
    next[0] = `${/^[-@+!:]*/.exec(words[0]!.value)![0]}${next[0]}`;
    // Word by word, so that line breaks and comments between them stay.
    words.slice(0, serve).forEach((word, index) => {
      let { start } = word;
      if (index >= next.length) while (/[ \t]/.test(text[start - 1]!)) start -= 1;
      const replacement = index === serve - 1 ? next.slice(index).join(" ") : (next[index] ?? "");
      edits.push({ start, end: word.end, text: replacement });
    });
  }
  let appended = "";
  for (const [flag, value] of [
    ["--base-dir", changes.baseDir],
    ["--host", changes.host],
    ["--port", changes.port?.toString()],
  ] as const) {
    if (value === undefined) continue;
    const found = flagValues(words, flag);
    if (found.length === 0) appended += ` ${flag} ${quoteUnitWord(value)}`;
    for (const { word, inline } of found) {
      const quoted = quoteUnitWord(value);
      edits.push({
        start: word.start,
        end: word.end,
        text: inline ? `${flag}=${quoted}` : quoted,
      });
    }
  }
  if (appended.length > 0) {
    const end = words.at(-1)!.end;
    edits.push({ start: end, end, text: appended });
  }
  return edits
    .toSorted((a, b) => b.start - a.start || b.end - a.end)
    .reduce(
      (result, edit) => result.slice(0, edit.start) + edit.text + result.slice(edit.end),
      text,
    );
}

/** The reason `host` cannot go on the command line, or undefined. */
export function hostProblem(host: string): string | undefined {
  if (/\s/.test(host)) return "it contains whitespace";
  if (host.includes("%")) return "it contains %, which systemd expands";
  if (NodeNet.isIP(host) !== 0) return undefined;
  const labels = host.replace(/\.$/, "").split(".");
  const isName =
    host.length <= 253 &&
    labels.every((label) => /^[A-Za-z0-9_]([\w-]{0,61}[A-Za-z0-9_])?$/.test(label)) &&
    !/^\d+$/.test(labels.at(-1)!);
  return isName ? undefined : "it is not an IP address or a host name";
}

export function parsePort(value: string): number | undefined {
  const port = /^\d{1,5}$/.test(value) ? Number(value) : 0;
  return port >= 1 && port <= 65_535 ? port : undefined;
}

export const serviceUrl = (host: string, port: number) =>
  `http://${formatHostForUrl(host)}:${port}`;

/** Where this machine reaches a server listening on `host`. */
export const localServiceUrl = (host: string | undefined, port: number) =>
  serviceUrl(
    host === undefined || host === "0.0.0.0" ? "127.0.0.1" : isWildcardHost(host) ? "::1" : host,
    port,
  );

export const isInServiceCgroup = (cgroup: string) =>
  /\/(?:lokal|fcode)\.service(\/|$)/m.test(cgroup);

/**
 * True when restarting the service would end this process: it runs in the unit itself, or in an
 * agent scope, which the next server stops as a leftover.
 */
export const endsWithServiceRestart = (cgroup: string) =>
  isInServiceCgroup(cgroup) || /\/app-t3code-agents[^/\n]*\.slice\//.test(cgroup);
