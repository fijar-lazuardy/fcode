# 09 — Desktop work log rows

Status: **done (2026-12-22)**, branch `feat/desktop-work-log`.

Commands, tool calls, searches, thinking and the other work items open to their details with a click.
Client-only.

- `app/worklog.go`: the rows, what each item type shows, and the state of open rows, kept per
  thread and item so that scrolling and streamed updates leave a row open.
- The server never streams command or tool output (`outputOmitted`). Opening a row fetches the item
  with `orchestration.getTurnItem`, as mobile does: once while it runs, and again when it ends.
- The server cuts output at 256 KB, and the row says so. The app lays out at most 24 KB or 300 lines
  of a block, the start and the end; Copy gives all of it.
- A row opens only if it has more to show than its own line. `file_change`, `checkpoint` and
  `proposed_plan` rows are unchanged.

## Different from T3

- No "N steps" group around a run of rows. T3 has one, with its own summaries and scroll handling,
  which is too much for this change.
- Long output leaves out its middle on screen. T3 lays out everything the server sends.

## Update (2026-12-25)

- Live output of an open running command streams via `orchestration.subscribeCommandOutput` (folded through `state/cmdoutput.go` and synced in `live.go`).
- Raster images in `dynamic_tool` results render as zoomable thumbnails via `assets.createUrl` (`_tag: "tool-output-image"`), omitting the redundant `[image]` line.
- `subagent`, `notification`, `thread_created`, and `fork` rows show **Open** when their target thread is in the shell.

## Not done

- On Linux, Pango adds a hyphen where it breaks a long word, also in output. Copy is unaffected.
- Not run in the real GTK window here; checked with rendered snapshots.
