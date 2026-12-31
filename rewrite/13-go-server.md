# 13 — Go server (`server_v2`)

A smaller fcode server in Go, built beside the Node one. Both answer the same clients over the same protocol. One test suite scores both, so "how complete is it?" is a number.

## Why

Measured 2026-12-26:

| Private memory                                    | Node   | Go test program |
| ------------------------------------------------- | ------ | --------------- |
| Code loaded, nothing running                      | 237 MB | 7 MB            |
| Idle, data open                                   | 303 MB | 12 MB           |
| After loading 20 large threads, 100 MB soft limit | –      | 116 MB          |

The Go program only read threads; it had no agents, events, login or git. The Node idle figure used a trimmed copy of the data, the Go figures a full copy.

## Rules

1. **Same protocol.** Desktop and mobile must not need to know which server they talk to.
2. **Tests first.** A level's checks pass on Node before anyone writes Go for that level.
3. **One level at a time.** Finish a level's gate before starting the next.
4. **Never the live data.** `server_v2` runs on a copy until the switch. Node stays the daily server and owns the database schema until then.
5. **Stream, don't load.** Long threads are paged or streamed, never held whole.
6. **Only what we use.** Anything under "Left out" needs a decision before it is built.
7. **Never read a provider's login token.** Run the official, unmodified tool and let it sign in and call its own service. Reusing its token, or posing as it, breaks the providers' terms and risks a suspension. If the tool does not report something, we do not show it.

## Levels

```mermaid
flowchart LR
  subgraph Core
    L0[0 Connect] --> L1[1 Read] --> L2[2 Organise] --> L3[3 Claude turn]
  end
  subgraph Daily use
    L4[4 Code tools] --> L5[5 Antigravity]
  end
  subgraph Advanced
    L6[6 Agent teams] --> L7[7 PRs and issues]
  end
  L3 --> L4
  L5 --> L6
  L7 --> L8[8 Switch over]
```

| Level         | What works when it is done                                                              | Gate                                                                        |
| ------------- | --------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| 0 Connect     | Pair, sign in, open the socket, stay connected, refuse a wrong version                  | The desktop app pairs with it                                               |
| 1 Read        | Thread list, open a thread, older history, search, catch up after reconnecting          | Under 60 MB idle on a full data copy                                        |
| 2 Organise    | Add projects; create, rename, pin, snooze, settle, archive and delete threads; settings | Every change survives a restart                                             |
| 3 Claude turn | Send, stream, approve, answer questions, interrupt, queue, resume, recover from a crash | A real working session from the desktop app. **Go / no-go for the project** |
| 4 Code tools  | Files, git status, diffs, checkpoints and rollback, worktrees, terminal                 | A full coding task without the Node server                                  |
| 5 Antigravity | Its sign-in, turns and approvals; switching provider; generated titles; Claude limits   | Same task as level 4, on Antigravity                                        |
| 6 Agent teams | Tools for agents (MCP), subagents, team briefs, scheduled tasks                         | A team finishes a task end to end                                           |
| 7 PRs, issues | Pull requests, Jira issues, phone notifications                                         | A PR reviewed from the desktop app                                          |
| 8 Switch over | Mobile checked, load and long-run tests, data moved, way back tested                    | A week of daily use, then Node is retired                                   |

**Left out for now:** Codex, Cursor, Grok, OpenCode, Pi, Muse, Kiro and fx; preview browser; device control; workflows; linked servers; guest links; speech; ChatGPT import; Antigravity limits and Claude reset credits (rule 7).

## The completeness suite

Lives in `apps/server/conformance`. It starts a server as a separate process on throwaway data and talks to it only over HTTP and WebSocket, as a real client would. It never imports server code, so the same checks run on both.

```
vp run conformance --target node      # must be 100 % of what is written
vp run conformance --target go        # the progress number
vp run conformance --target go --level 1
```

- One folder per level. Each check has a stable id, such as `read.thread-history`.
- The client uses the schemas in `packages/contracts`, so a wrong field fails too.
- Agent turns use the real `claude` command against a fake API: no quota, same answer every time.
- The report shows passed / total per level, plus idle memory. Checks that are planned but not written are listed apart and never count as passed.
- A check that fails on Node is a wrong check, not a missing Go feature.

## How a level is built

1. **Research** lists what the clients call for this level and how Node behaves.
2. **Write the checks** and get them to 100 % on Node.
3. **Build** in `server_v2` until they pass on Go.
4. **Review** the code against the checks and the memory limit.
5. **Gate:** try it with the desktop app. Pass, and the next level opens. Fail, and stop to decide.

## Biggest risks

| Risk                                    | Level | What we do                                                                    |
| --------------------------------------- | ----- | ----------------------------------------------------------------------------- |
| No official Go Agent SDK for Claude     | 3     | Talk to the `claude` command directly. Prove it early; it decides the project |
| Node keeps changing while Go catches up | all   | New server features get a check here in the same change                       |
| Two servers writing one database        | 8     | Never at the same time. Copy until the switch, and keep a backup              |
| Rebuilding everything out of habit      | all   | "Left out" is the default                                                     |

## First step

- `server_v2/`: a Go module that starts with the same flags as Node (`serve --base-dir --host --port`) and answers the environment check. Nothing more.
- `apps/server/conformance/`: the runner, the report and the checks for levels 0 and 1, passing on Node.

## Status

| Level | Checks written | Node | Go  |
| ----- | -------------- | ---- | --- |
| 0–8   | none yet       | –    | –   |
