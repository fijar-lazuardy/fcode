# Workflows

A workflow is a TypeScript script that chains agents, plain code, schedules, webhooks, issue and pull request events, and questions to you into one durable run that survives server restarts. Each step's result is saved when it succeeds, so restarts pick up where the run left off and failures do not lose earlier work. Workflows are an early feature: start runs from the command line or a trigger, and follow them on your phone.

For one prompt on a timer or webhook, use a scheduled task. Use a workflow when work has stages, such as triage, a fix, your approval, and a release.

## Turn on workflows

Workflows are off by default, and the apps have no switch for them yet. On the server, add this to
`~/.lokal/userdata/settings.json`, keeping what is already there:

```json
{ "workflowsEnabled": true }
```

While it is off, nothing in the workflows folder runs. Runs are kept and go on once it is on again.

## Create a workflow

Workflow files live in `~/.lokal/workflows/` (or wherever `T3CODE_WORKFLOWS` points: a folder or a single file). The server watches the folder and reloads changes without a restart.

- **Ask an agent (recommended):** copy the [`t3-workflows` skill](../../skills/t3-workflows/SKILL.md) into your agent's skills folder (such as `~/.claude/skills/` or `~/.agents/skills/`) and describe what you want.
- **Edit directly:** write files in `~/.lokal/workflows/` on the server.

A small workflow, saved as `~/.lokal/workflows/release.ts`:

```ts
const { workflow, step, ask, stop, title } = T3;

export default workflow(
  "release",
  { version: 1, payload: Schema.Struct({ name: Schema.String }) },
  Effect.fn(function* (payload) {
    yield* title(`Release ${payload.name}`);
    const notes = yield* step("notes", { returns: Schema.String }, Effect.succeed("3 fixes"));
    const answer = yield* ask("ship", {
      title: `Ship ${payload.name}? ${notes}`,
      choices: ["Ship", "Hold"],
    });
    if (Option.isNone(answer) || answer.value.choice !== "Ship") return yield* stop("held back");
    return { shipped: payload.name };
  }),
);
```

Start it with `lokal workflow start release --input '{"name":"v1.4"}' --key v1.4`, then answer its question in the app. `T3`, `Effect`, `Schema` and `Option` are provided; a workflow file imports nothing from T3 or Effect. Name files with letters, digits, `-`, `_` and `.`; other names are skipped with a warning.

Saving checks that the file loads, does not duplicate a workflow name and version, and does not remove a version with unfinished runs. A file that fails these checks keeps its last working version, and the server log says why; other files are not affected. A change held back by unfinished runs goes in by itself once those runs end or are cancelled. Mistakes inside a workflow body surface when a run hits them and pauses. To change steps while runs are unfinished, add the new body under a higher `version` and keep the old one until those runs end.

Dot-files and subfolders are ignored. Keep shared helpers in a subfolder and restart the server after editing an imported file.

## Start and steer

```sh
lokal workflow start <name> --input '<json>' --key <key>
lokal workflow list [--status paused] [--tag <tag>]
lokal workflow show <run>
lokal workflow resume <run>
lokal workflow cancel <run> [--reason '<why>']
lokal workflow questions [--kind <kind>]
lokal workflow signal '{"choice":"yes"}' --run <run> --wait <name>
lokal workflow signal '<json>' --workflow <name> --channel <channel>
lokal workflow hooks
lokal workflow store list
lokal workflow store set <key> '<json>'
```

Every start needs a `--key`: starting twice with the same key returns the same run, even after a version bump, so retries do not duplicate work. Use `signal` with `--run` and `--wait` to answer a question or wake a run, or with `--workflow` and `--channel` to wake whichever run waits on that channel. A signal for a question that is no longer open is kept for a later wait rather than refused, so check `lokal workflow questions` first. Use `store` to read or change state kept between runs.

## Kinds of question and tags

A workflow that asks more than one kind of question can name the kinds, so you can answer one kind at a time. List them in the workflow's options with the label to show, and give each `ask` its `kind`:

```ts
const { workflow, ask, tags, Issue } = T3;

workflow(
  "triage",
  {
    version: 1,
    payload: Issue,
    asks: { feature: "Feature wanted?", intended: "Bug or intended?" },
  },
  Effect.fn(function* (issue) {
    yield* tags(["backlog"]);
    yield* ask("wanted", {
      kind: "feature",
      title: `Build ${issue.title}?`,
      choices: ["Yes", "No"],
    });
  }),
);
```

Under **Needs you**, a picker then shows each kind with how many questions of it are open, and **Other** for the rest; your pick is remembered on that device. A question whose kind is not in the workflow's own `asks` is asked like any other and shows under **Other**, as do questions asked without a kind. `lokal workflow questions --kind feature` lists the questions asked with exactly that kind from the CLI.

`tags([...])` labels a run for `lokal workflow list --tag backlog`, whether or not it waits on anyone.

## Triggers

- **Schedules:** `every` runs on an interval, starting one interval after the workflow loads; `daily` runs at a local time of day (a time missed by more than 10 minutes while the server is down is skipped).
- **Webhooks:** `lokal workflow hooks` prints each hook's path; prepend your server's address, such as `http://100.x.y.z:13780`. Only services that can reach your server can call it. The path contains the hook's secret, so share it only with the sender. A sender's retry that repeats its delivery header (such as GitHub's `X-GitHub-Delivery`) starts no second run, and bodies over 1 MiB are refused. A hook starts at most 60 runs a minute; requests past that get `429` and can be sent again a minute later. Organization policies blocking webhook tasks block workflow webhooks too.
- **Issues and pull requests:** workflows can start on new issues or pull requests and read, comment on, or update them through the [accounts](./source-control.md#connect-an-account) on the server, with no webhook. Lokal checks roughly once a minute, and only items opened after the workflow was first loaded start runs.

## Follow runs in the app

The phone app has a **Workflows** page. It lists the runs of your servers. Open a run to see its steps, answer
its questions, resume it when it is paused, or cancel it. Skipped runs stay hidden until you show them.

Runs a workflow chose to skip are deleted after a while; each workflow keeps its latest 500. Change the number
with `"workflowSkippedRunsKept"` in `userdata/settings.json`; 0 keeps none. Runs that did anything else are
never deleted.

### Agent threads

Each `agent` step runs in an ordinary thread, left out of thread lists (including `lokal thread list`). Open it from the run to watch it live, read its transcript, or send follow-up messages; the thread links back to the run.

An `agent` step can launch a new thread with its own `workspace` (such as a worktree), `runtimeMode`, `interactionMode`, `title`, and typed `returns`, or continue an earlier step's thread. Runs can set their display name with `title(text)`. An `agent` step can also target a project on a [linked server](./remote-access.md#link-two-servers); the run itself stays on the server that started it.

### Failures, pause, and cancel

A plain code step runs once unless it asks for retries. When a step fails, the run pauses there instead of losing earlier work:

- **Code step failures** retry automatically after 5, 20, and 80 minutes by default, or immediately when you resume; only that step runs again.
- **Agent failures**, when an agent ran and gave up or timed out, pause and wait for you to resume rather than retrying automatically. An agent that could not be started at all, for example because its environment was offline, retries on its own like a failed step.

Cancelling a run stops its active agent turns and cancels child runs it invoked. A cancelled run cannot be resumed.

## Limits

- Runs live on the server that started them and only advance while it is running; use an always-on machine for schedules or webhooks you cannot miss.
- Keep older workflow versions defined until their unfinished runs end or are cancelled.
- Signals sent to a `channel` before a run waits on it are kept for 7 days by default.
