#!/usr/bin/env node
// An eval script, not server code: it runs a throwaway server and reads its database directly.
// @effect-diagnostics nodeBuiltinImport:off globalTimers:off globalConsole:off preferSchemaOverJson:off
import * as NodeChildProcess from "node:child_process";
import * as NodeCrypto from "node:crypto";
import * as NodeFS from "node:fs";
import * as NodeOS from "node:os";
import * as NodePath from "node:path";
import * as NodeSqlite from "node:sqlite";
import * as NodeTimersPromises from "node:timers/promises";
import * as NodeUtil from "node:util";

import { type Case, cases, type Outcome } from "./cases.ts";

const { values } = NodeUtil.parseArgs({
  options: {
    out: { type: "string" },
    lead: { type: "string", default: "opencode:opencode/big-pickle" },
    worker: { type: "string", default: "opencode:opencode/big-pickle" },
    case: { type: "string", multiple: true },
    samples: { type: "string", default: "1" },
    minutes: { type: "string", default: "5" },
  },
});
if (!values.out) {
  throw new Error(
    "Use --out <directory> [--lead <provider>:<model>] [--worker <provider>:<model>].",
  );
}
const outDirectory = NodePath.resolve(values.out);
const server = NodePath.resolve(import.meta.dirname, "../../apps/server");
const template = NodePath.resolve(import.meta.dirname, "app");

const selection = (value: string) => {
  const colon = value.indexOf(":");
  if (colon < 1) throw new Error(`"${value}" is not <provider>:<model>.`);
  return { instanceId: value.slice(0, colon), model: value.slice(colon + 1) };
};
const lead = selection(values.lead);
const worker = selection(values.worker);

// This process may itself run inside a thread, whose variables would point the server at it.
const environment = Object.fromEntries(
  Object.entries(process.env).filter(([name]) => !/^(T3|LOKAL|FCODE|CLAUDE)/.test(name)),
);

const settingsFor = (entry: Case) => {
  const member = { modelSelection: worker };
  return {
    providerInstances: {
      opencode: { driver: "opencode", enabled: true },
      antigravity: { driver: "antigravity", enabled: true },
      codex: { driver: "codex", enabled: entry.implementationOff !== true },
    },
    defaultAgentTeamId: "eval",
    agentTeams: {
      eval: {
        name: "Eval",
        lead,
        planApproval: false,
        ...(entry.flow === undefined ? {} : { flow: entry.flow }),
        ...(entry.maxReviewRounds === undefined ? {} : { maxReviewRounds: entry.maxReviewRounds }),
        roles: {
          research: member,
          plan: member,
          implementation: entry.implementationOff
            ? {
                modelSelection: { instanceId: "codex", model: "gpt-6-luna" },
                ...(entry.implementationBackup ? { fallbacks: [worker] } : {}),
              }
            : member,
          review: member,
          advisor: member,
        },
      },
    },
  };
};

const parse = (value: unknown): Record<string, any> => JSON.parse(String(value));

function readOutcome(home: string, changedFiles: number): Outcome {
  const file = NodePath.join(home, "userdata/statev2.sqlite");
  const database = new NodeSqlite.DatabaseSync(file, { readOnly: true });
  try {
    const threads = database
      .prepare(
        "SELECT payload_json AS json FROM orchestration_v2_projection_threads ORDER BY created_at",
      )
      .all()
      .map((row) => parse(row["json"]));
    const root = threads.find((thread) => thread["lineage"]?.parentThreadId == null);
    if (root === undefined) {
      return {
        reply: "",
        lastReply: "",
        delegated: [],
        verdicts: [],
        refused: 0,
        nativeSubagents: 0,
        leadEdits: 0,
      };
    }
    const items = database
      .prepare(
        "SELECT payload_json AS json FROM orchestration_v2_projection_turn_items WHERE thread_id = ? ORDER BY ordinal",
      )
      .all(root["id"])
      .map((row) => parse(row["json"]));
    const ours = items.filter(
      (item) => item["type"] === "subagent" && item["origin"] === "app_owned",
    );
    const replies = items
      .filter((item) => item["type"] === "assistant_message")
      .map((item) => String(item["text"]));
    const verdicts = database
      .prepare(
        "SELECT payload_json AS json FROM orchestration_v2_projection_subagents WHERE thread_id = ? AND origin = 'app_owned' ORDER BY started_at",
      )
      .all(root["id"])
      .flatMap((row) => parse(row["json"])["reviewVerdict"]?.outcome ?? []);
    return {
      reply: replies.join("\n\n"),
      lastReply: replies.at(-1) ?? "",
      verdicts,
      // The refusal comes back as a tool's result, in whatever shape the provider records it.
      refused: items.filter(
        (item) =>
          item["type"] !== "assistant_message" &&
          /follows its steps in order, and|A review failed, and this team allows/.test(
            JSON.stringify(item),
          ),
      ).length,
      delegated: ours.map((item) => ({
        role: /Act as the (\w+) sub-agent/.exec(item["prompt"] ?? "")?.[1] ?? "none",
        model:
          threads.find((thread) => thread["id"] === item["childThreadId"])?.["modelSelection"]
            .model ?? "unknown",
      })),
      nativeSubagents: items.filter(
        (item) => item["type"] === "subagent" && item["origin"] !== "app_owned",
      ).length,
      leadEdits: ours.some((item) =>
        /Act as the implementation sub-agent/.test(item["prompt"] ?? ""),
      )
        ? 0
        : changedFiles,
    };
  } finally {
    database.close();
  }
}

async function runCase(entry: Case) {
  // Evals may run side by side.
  const port = NodeCrypto.randomInt(20_000, 30_000);
  const root = NodeFS.mkdtempSync(NodePath.join(NodeOS.tmpdir(), "agent-teams-"));
  const [home, app] = [NodePath.join(root, "home"), NodePath.join(root, "app")];
  NodeFS.mkdirSync(NodePath.join(home, "userdata"), { recursive: true });
  NodeFS.writeFileSync(
    NodePath.join(home, "userdata/settings.json"),
    JSON.stringify(settingsFor(entry)),
  );
  NodeFS.cpSync(template, app, { recursive: true });
  const git = (...args: ReadonlyArray<string>) =>
    NodeChildProcess.execFileSync(
      "git",
      ["-c", "user.name=eval", "-c", "user.email=e@example.com", ...args],
      { cwd: app },
    );
  const changed = () => String(git("status", "--porcelain")).split("\n").filter(Boolean).length;
  git("init", "-q");
  git("add", ".");
  git("commit", "-qm", "Notes app");

  const start = (args: ReadonlyArray<string>) =>
    NodeChildProcess.spawn(process.execPath, ["src/bin.ts", ...args], {
      cwd: server,
      env: environment,
    });
  const running = start([
    "serve",
    "--base-dir",
    home,
    "--host",
    "127.0.0.1",
    "--port",
    String(port),
    app,
  ]);
  let log = "";
  running.stdout.on("data", (chunk) => (log += chunk));
  running.stderr.on("data", (chunk) => (log += chunk));
  const cli = async (args: ReadonlyArray<string>) => {
    const child = start(args);
    let output = "";
    child.stdout.on("data", (chunk) => (output += chunk));
    child.stderr.on("data", (chunk) => (output += chunk));
    await new Promise((resolve) => child.on("close", resolve));
    return output;
  };
  const until = async (seconds: number, done: () => boolean) => {
    for (let waited = 0; waited < seconds; waited++) {
      if (done()) return true;
      await NodeTimersPromises.setTimeout(1_000);
    }
    return false;
  };
  try {
    if (!(await until(60, () => log.includes("server is ready")))) {
      throw new Error(`The server did not start:\n${log}`);
    }
    await cli(["project", "add", "--base-dir", home, app]);
    const cache = NodePath.join(home, "caches", `${lead.instanceId}.json`);
    await until(
      45,
      () =>
        NodeFS.existsSync(cache) &&
        /"status":\s*"(ready|warning)"/.test(NodeFS.readFileSync(cache, "utf8")),
    );
    let ended: string | undefined;
    void cli([
      "thread",
      "start",
      "--base-dir",
      home,
      "--provider",
      lead.instanceId,
      "--model",
      lead.model,
      "--wait",
      "--json",
      app,
      entry.prompt,
    ]).then((output) => (ended = output));
    const finished = await until(
      Number(values.minutes) * 60,
      () => ended !== undefined || entry.decided?.(readOutcome(home, changed())) === true,
    );
    const outcome = readOutcome(home, changed());
    // The app's own tests say whether what the team left behind works.
    const tests = NodeChildProcess.spawnSync(process.execPath, ["--test"], { cwd: app });
    const failed = /"status":"failed"[^}]*"error":"([^"]*)/.exec(ended ?? "")?.[1];
    return {
      outcome,
      problems: [
        ...(failed === undefined ? [] : [`the lead failed: ${failed}`]),
        ...(finished ? [] : [`not done after ${values.minutes} minutes`]),
        ...(entry.decided === undefined && tests.status !== 0 ? ["left the tests failing"] : []),
        ...(outcome.nativeSubagents > 0 ? ["used its provider's own subagents"] : []),
        ...entry.problems(outcome),
      ],
    };
  } finally {
    running.kill();
    await new Promise((resolve) =>
      running.exitCode === null ? running.on("close", resolve) : resolve(null),
    );
    NodeFS.rmSync(root, { recursive: true, force: true });
  }
}

NodeFS.mkdirSync(outDirectory, { recursive: true });
const results = NodePath.join(outDirectory, "results.jsonl");
const selected = values.case ? cases.filter((entry) => values.case!.includes(entry.id)) : cases;
for (const entry of selected) {
  for (let sample = 1; sample <= Number(values.samples); sample++) {
    const { outcome, problems } = await runCase(entry);
    NodeFS.appendFileSync(
      results,
      `${JSON.stringify({ lead: values.lead, case: entry.id, sample, problems, ...outcome })}\n`,
    );
    const handed =
      outcome.delegated.map((task) => `${task.role}(${task.model})`).join(", ") || "nothing";
    console.log(
      `${problems.length === 0 ? "pass" : "FAIL"} ${entry.id} #${sample}: handed out ${handed}${problems.map((problem) => `\n       ${problem}`).join("")}`,
    );
  }
}
