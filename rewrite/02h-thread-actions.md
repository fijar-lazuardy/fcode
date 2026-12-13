# 02h — Thread actions: rename, pin/unpin, archive/unarchive

Source rows:

- [02e §4](02e-upstream-desktop-features.md#4-threads-sidebar-and-navigation): Thread rename ❌, Pin/unpin thread ❌, Archive/unarchive thread ❌.
- [02d §1](02d-desktop-features.md#1-threads-and-chat-timeline): "**K** Thread actions: rename, archive/unarchive, pin".

## Why this one

It's a real user-facing feature, not polish. The three actions belong together: they share one menu, one command path and one error path. They're still bounded, because **the server, contracts and MCP tools already have everything**. Only the Go desktop changes.

What already exists:

| Need                | Where                                                                                                                                                                                                          |
| ------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Rename              | `thread.metadata.update` with `title` (`TrimmedNonEmptyString`), `packages/contracts/src/orchestrationV2.ts:3473`                                                                                              |
| Pin / unpin         | `thread.pin` (optional `orderKey`) / `thread.unpin`, `:3428` / `:3434`                                                                                                                                         |
| Archive / unarchive | `thread.archive` / `thread.unarchive`, `:3359` / `:3375`                                                                                                                                                       |
| Archived list       | RPC `orchestration.getArchivedShellSnapshot`, input `{}`, output `{projects, threads}`, `:4778`                                                                                                                |
| Live updates        | The shell stream sends `thread.updated` with `location: "active" \| "archive"`. `state.Shell.Apply` already drops a thread from the list when it moves to `archive` (`desktop/internal/state/shell.go:92-97`). |
| Pin fields          | `pinnedAt`, `pinOrderKey` on the thread shell (`orchestrationV2.ts:548-550`)                                                                                                                                   |
| Sending commands    | `App.command(e, cmd, failedPrefix, done)` adds `commandId` and calls `Dispatch` (`desktop/internal/app/turncontrol.go:14`)                                                                                     |
| Right-click menu    | `ui.Element.ContextMenu(func(m *ui.Menu))`, `ui.MenuButton`, `ui.Modal`; the headless `Tester` has `RightClick`, `Menu`, `ChooseMenuItem`                                                                      |
| Error toast         | `(*ui.Context).Toast(message)`                                                                                                                                                                                 |

Server rules to follow, not repeat (`apps/server/src/orchestration-v2/Orchestrator.ts:4601-4626`):

- Archive is refused if the thread is already archived, or if it has running delegated tasks (subagents).
- Unarchive is refused if the thread isn't archived.
- Pin also un-settles and un-snoozes the thread. The desktop shows neither state, so this has no visible effect here.

Left out, each a separate later item:

- Delete: it can't be undone, needs a confirmation step, and upstream makes confirmations configurable.
- Settle, snooze, regenerate title, copy reference (02d lists these as **M**).
- Drag to reorder pins: needs `thread.pin.reorder` and drag-and-drop.
- An Undo toast after archiving.

## Behavior

### Entry points

1. **Right-click a thread row in the sidebar.** This is the main way in, and it works on any thread, including ones that aren't open.
2. **A `⋯` menu button in the thread view header.** This acts on the open thread. It's there so people can find the actions without knowing to right-click.
3. **App menu → Thread.** Adds `Rename Thread…`, `Pin Thread` / `Unpin Thread`, and `Archive Thread`, all acting on the open thread. They're disabled when no thread is open. No new shortcuts. (Upstream binds some of these, but fcode's shortcuts aren't configurable yet, so adding fixed ones would only cause collisions.)
4. **Settings → Archived threads.** The only place to unarchive. See below.

All four use the same three `App` methods (`renameThread`, `setPinned`, `setArchived`). No entry point has its own copy of the logic.

### Menu contents (rows and the `⋯` button)

```
Rename…
Pin            (or Unpin, if pinned)
─────────
Archive
```

Archive is disabled while the thread has a run going (`ActiveRunID != nil`); the label then reads "Archive (stop the turn first)". The server would allow it, but archiving a running thread hides the run from the user, and it's unclear what happens to the run (see open question 1). Blocking it in the client is the safe default, and lifting it later is easy.

### Rename

- Opens a `ui.Modal` with a text input filled with the current title and the text selected. `Enter` or the **Rename** button saves; `Esc`, a click outside, or **Cancel** closes it.
- Spaces at the ends are trimmed. Saving an empty title or the unchanged title just closes the modal without sending anything (the server rejects empty titles anyway).
- While saving, the button reads "Renaming…" and is disabled. On success the modal closes, and the new title reaches the sidebar, the header and the window title (02f) through the shell and thread streams. There's no optimistic update, so the server stays in charge of the value.
- On failure the modal stays open with the error message under the field, so the typed text isn't lost.

### Pin / unpin

- In the sidebar, pinned threads sort **first within their project**, ordered by `pinnedAt` (oldest pin first, so the order stays put), then the unpinned threads, newest first as today.
- Pinned rows show a small pin icon before the status pill.
- The order goes into `Env.sorted()`, so `Ctrl+Tab` / `Ctrl+Shift+Tab` (`threadOrder`) follows the sidebar order without extra code.
- No `orderKey` is sent; the server appends.

### Archive / unarchive

- Archive sends `thread.archive`. The thread's next `thread.updated` comes with `location: "archive"`, and the existing reducer removes it from the sidebar.
- If the archived thread is the one open: when the shell update arrives and the open thread is gone from `e.shell.Threads`, the app calls `leavePage()` and shows the empty view. This check lives in `shellChanged` (main thread, `notify.go:56`), so it also covers a thread archived from another device or by an agent through MCP.
- **Settings → Archived threads**, one group per server:
  - Opening Settings calls `orchestration.getArchivedShellSnapshot` once per connected server. The list shows the title, project name and archived date, plus an **Unarchive** button per row.
  - Unarchive sends `thread.unarchive` and then removes the row from the list. The thread comes back into the sidebar through the shell stream.
  - The list is fetched once when Settings opens; there's no live subscription (YAGNI). It's refetched each time Settings opens. Empty state: "No archived threads."
  - An offline server shows its connection status instead of a list.

### Errors

Rename errors appear inside the modal. Pin, archive and unarchive errors are toasts, such as "Couldn't archive: Thread … has running delegated tasks…", using `friendly(err)`. A toast is used because these actions can target a thread that isn't open, and `a.sendErr` only shows on the thread page.

Toasts need a `ui.Context`, but command results come back through `win.Update` outside `View`. So: set `a.toast = msg` in the callback; in `View`, if `a.toast != ""`, call `c.Toast(a.toast)` and clear it.

## Design

### State (`internal/state/types.go`)

Add to `ThreadSummary`:

```go
PinnedAt *string `json:"pinnedAt"`
```

`pinOrderKey` isn't read, since there's no reordering. Add a new type for the archived snapshot, reusing `Project` and `ThreadSummary` plus `ArchivedAt`:

```go
type ArchivedShell struct {
	Projects []Project         `json:"projects"`
	Threads  []ArchivedThread  `json:"threads"`
}
type ArchivedThread struct {
	ThreadSummary
	ArchivedAt string `json:"archivedAt"`
}
const ArchivedShellRPC = "orchestration.getArchivedShellSnapshot"
```

### New file `internal/app/threadactions.go` (~150 lines)

```go
func (a *App) renameThread(e *Env, threadID, title string, done func(error))
func (a *App) setPinned(e *Env, threadID string, pinned bool)
func (a *App) setArchived(e *Env, threadID string, archived bool, done func(error))
func (a *App) threadMenu(m *ui.Menu, e *Env, th state.ThreadSummary)  // shared by row, ⋯ button
func (a *App) renameModal(c *ui.Context)                              // drawn once from View
type renameForm struct{ open bool; envID, threadID, text, err string; busy bool }
```

The methods are thin wrappers around `a.command`. The `failed` prefix goes to the toast instead of `sendErr`: add a small `commandToast` variant, or pass the error to `done` and leave the toast to the caller. Pick whichever reads cleaner; don't change `a.command`'s existing callers (Rule 3).

`threadMenu` reads the summary passed in. It takes no lock itself, because callers already hold `e.mu` while drawing the sidebar. The click handlers only capture IDs and run after the frame, so nothing they do happens while the lock is held.

### Edits

- `sidebar.go`
  - In `threadRow`, attach `.ContextMenu(func(m){ a.threadMenu(m, e, th) })` to the row button and add the pin icon.
  - In `Env.sorted`, sort pinned threads first by `PinnedAt`, then by `UpdatedAt` descending. Keep it a stable sort.
- `thread.go`: add a `⋯` `ui.MenuButton` to the header (where the title and status are drawn) that calls the same `threadMenu`. Shown only on `pageThread`.
- `notify.go` `shellChanged`: if `a.page == pageThread`, `a.envID == envID` and the thread is no longer in that server's shell, call `a.leavePage()` and set `a.page = pageNone`, `a.selected = ""`.
- `settings.go`: add an "Archived threads" section, with `archivedForm{ loading, err, byEnv map[string]state.ArchivedShell }`. Fetch with `later(...)` when Settings opens, using the same hook that already starts `watchAccess`. Drop the data in `leavePage`.
- `shortcuts.go` / `Command` enum: add `CmdRenameThread`, `CmdTogglePin`, `CmdArchiveThread`. `RunCommand` acts on the open thread and does nothing without one.
- `main.go` `appMenu`: three items under "Thread", plus a separator. Disabled state: MyGo `MenuItem.Enabled`, if the static menu supports changing it; otherwise leave them always enabled and do nothing when no thread is open. Check during the work.
- `app.go` `View`: draw `a.renameModal(c)` and the pending toast.

Icons: reuse the existing icon set (`iconPin` if present, otherwise add one glyph the same way existing icons are defined).

## Tests

Use the existing `harness` (`app_test.go`): `h.shell`, `h.click`, the fake backend `h.b`. Check whether the fake backend records `Dispatch` payloads (the model picker tests send `thread.model-selection.set`, so it probably does); if not, add a `dispatched []map[string]any` slice.

New file `threadactions_test.go`. Each case says what failure it prevents:

1. **Right-click → Rename sends the trimmed title**, and does nothing for an empty or unchanged title. Prevents sending titles the server will reject, and pointless writes.
2. **A failed rename keeps the modal open with the error and the typed text.** Prevents losing the user's input.
3. **Pin moves the thread to the top of its project and changes `threadOrder`.** Feed a shell update with `pinnedAt` set and check the sidebar order and the `Ctrl+Tab` order. Prevents the sidebar and keyboard navigation from disagreeing.
4. **The menu shows Unpin for a pinned thread and sends `thread.unpin`.** Covers the way back.
5. **Archive is disabled while a run is going.** Prevents hiding a live run.
6. **Archiving the open thread, through a `thread.updated` with `location: "archive"` and no menu click, closes the page.** Covers archives from other devices and from agents, which is why the check is in `shellChanged`.
7. **Settings lists archived threads per server, and Unarchive sends `thread.unarchive` and removes the row.** Covers the way back for archive.
8. **A failed archive shows a toast with the server's message.** Prevents silent failures for threads that aren't open.
9. **App-menu commands do nothing without an open thread.** Prevents a nil or empty-ID dispatch.

Make each test fail before the code exists. Run with `cd desktop && go test ./internal/... && go vet ./...`.

## Manual verification

Run `go tool mygo dev` against the live fcode server. Use a **disposable project or thread**, not real work, because archive and rename change real server data.

- Rename from the sidebar menu, from `⋯`, and from Thread → Rename Thread…. All three should update the sidebar, header and window title.
- Pin two threads: they go to the top in pin order. Unpin one: it drops back into date order. `Ctrl+Tab` follows the sidebar.
- Archive an idle thread while it's open: the page closes and the row disappears. Settings → Archived threads lists it; Unarchive brings it back.
- Try to archive a running thread: the menu item is disabled with the reason.
- Archive a thread from another client or through MCP: the desktop drops it live, and closes it if it was open.
- With two paired servers, the archived list is grouped by server and the actions go to the right server.
- Right-click on Linux: check that the menu draws, and that right-clicking a row doesn't also select it (check what MyGo does here; selecting is fine if it does).

## Surfaces checklist (AGENTS.md "Hit every surface")

- **Entry points:** sidebar menu, header `⋯`, app menu, Settings. There's no command palette in the desktop yet (02e §1 ❌), so there's nothing to wire there.
- **Clients:** desktop only. Mobile was removed; `apps/web` is out of scope.
- **Providers:** not affected.
- **Agents:** already covered on the server: `apps/server/src/mcp/toolkits/thread/handlers.ts` handles archive. The desktop only has to react to changes coming in on the stream (test 6).
- **Contracts:** no change; the desktop reads fields that already exist.
- **Reverse states:** pin ↔ unpin in the same menu; archive ↔ unarchive in Settings; rename is its own way back.
- **Connection modes:** commands go to the thread's own server; the Settings list is grouped by server; offline servers show their status.
- **Languages:** desktop is English only.
- **Docs:** change the three 02e §4 rows to ✅ and tick the 02d item. No `docs/` change: nothing here crosses component boundaries.

## Steps

1. State: add `PinnedAt`, the `ArchivedShell` types and the RPC name. Add a test that decodes a real `pinnedAt` and `location: "archive"` shell sample.
2. `threadactions.go`: the three methods, `threadMenu`, `renameModal`, and the toast plumbing in `View`.
3. Sidebar: context menu, pin icon, pinned-first `sorted()`.
4. Thread header `⋯`. App-menu commands.
5. `shellChanged`: close a vanished open thread.
6. Settings → Archived threads.
7. Tests 1–9, each failing first and then passing.
8. `go vet`, `go test`, manual checks, and update the 02e/02d rows.

Estimate: about 350 lines of code across 7 files and about 300 lines of tests. Make it one commit (`feat(desktop): rename, pin and archive threads`), or two if the archived list in Settings grows large. Ship it as one PR either way.

## Open questions

1. **Archiving a running thread.** The server allows it as long as no delegated tasks are running. Does it stop the run, or leave it running hidden? The plan blocks it in the client for now. To check, read the `thread.archive` handling in `Orchestrator.ts` before lifting the block.
2. **Where unarchiving lives.** Settings (planned; upstream has an archived-threads settings page too), or a collapsible "Archived" section at the bottom of each project in the sidebar? The sidebar option is easier to find, but it would need the archived list kept live, meaning a second subscription or a refetch after every archive.
3. **Should Delete be in this pass,** inside the same menu, with a confirmation modal and `onlyIfUnused: false`? Default: no. It can't be undone, and it deserves its own plan.
