# 06 — Desktop sidebar: T3-style thread list

Status: **done (2026-12-21)**

## Why

The desktop sidebar listed threads as single-line rows (title + a status pill) under project
headers. The user asked for T3's richer list: status grouping (Working / Settled) and per-row
context — provider, branch, and linked PR. All of it is already on the wire; the shell thread
(`OrchestrationV2ThreadShell`) carries `providerInstanceId`, `branch`, `branchPullRequest` /
`pullRequests`, and settled state. Client-only change — no server or contract change.

## Decision

Keep project headers (and their per-project New-thread button); group **within** each project.
Chosen over a flat T3-style list so multi-project and the per-project composer entry survive.

## What landed

- **Data** (`state/types.go`, `state/config.go`): `ThreadSummary` now decodes `providerInstanceId`,
  `branch`, `branchPullRequest`, `pullRequests`; helpers `IsWorking()` and `LinkedPullRequest()`
  (branch PR first, else the first link, borrowing PR state from a matching link). `Config.Provider`
  resolves an instance id to its driver for the glyph.
- **Grouping** (`sidebar.go`): per project, threads split into a **Working** group (a live run or one
  waiting on the user), the **open** threads (pinned-first, ungrouped), and a collapsed **Settled**
  group. Each group is a collapsible header with a count; Working defaults open, Settled defaults
  collapsed. Collapse state is per env|project|group in `App.groupCollapse`.
- **Rows**: two lines now — a leading provider glyph (reusing `providerIcon`; a chat icon when the
  provider is unknown), the title with its status mark (needs-you / running / archived / snoozed
  pill, or unread dot), then a metadata line with the branch (git-branch icon, truncated), the PR
  (`#123`, colored by state), and a compact relative time (`relTime`).

## Tests

`sidebar_test.go` — grouping (Working shown, Settled collapsed then expands/collapses) and row
metadata (branch + `#123`). `threadactions_test.go` updated: the settled "Done" thread is reached by
expanding its Settled group first (its reopen behavior is unchanged). `go test ./...` → **156
passed**; `go build`, `go vet`, `gofmt` clean. Snapshot `testdata/out/sidebar-groups.png` (gitignored)
eyeballed: matches the T3 reference — provider glyphs, Working/Settled headers with counts, the
running pill, and the branch + PR line.

### Out of scope / follow-ups

- Flat (no project header) layout and sort/grouping settings.
- A per-row provider/time on the title line vs. the metadata line (kept metadata-line time, like T3).
- **Not visually exercised in the running GTK desktop app** in this environment (no display); built on
  the harness render snapshot. A real-app pass is the gating follow-up.
