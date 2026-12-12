# 02f — Window title reflects the current thread and its status

Source row: [02e §12](02e-upstream-desktop-features.md#12-notifications-attention-and-app-identity),
"Window title reflects current thread/status — ❌ Fixed `fcode` title".

## Why this one

It is the smallest ❌ row in 02e that is real work with no server, wire, or
contract change:

- The window is created once with `Title: "fcode"` ([main.go:68](../desktop/main.go)) and never changes.
- MyGo v0.10.0 already has `(*mygo.Window).SetTitle(string)` (`window.go:1134`). It runs through
  `onMain`, so it is a direct call when made from the main thread (no deadlock from a frame).
- Everything the title needs is already on the client: page, selected env/thread, `ThreadSummary.Title`,
  `ActiveRunID`, `PendingRuntimeRequest`, and `Thread.Info.Title`.
- There is already a matching pattern: `Options.SetBadge` + the cached `App.badge` field in
  [notify.go](../desktop/internal/app/notify.go).

Rejected as "simplest": window-bounds persistence (needs file format + restore edge cases across
monitors), thread rename / archive / delete (server RPC + confirmation UI + reverse states),
zoom (MyGo UI scale plumbing), external links (needs a routing decision).

## Behavior

Title is derived from what the content pane shows. Separator is an en dash with spaces (`—`).

| Page                    | Title                             |
| ----------------------- | --------------------------------- |
| Thread, waiting on user | `<thread> (needs you) — fcode`    |
| Thread, run active      | `<thread> (running) — fcode`      |
| Thread, idle / finished | `<thread> — fcode`                |
| New thread              | `New thread in <project> — fcode` |
| Settings                | `Settings — fcode`                |
| Add project             | `Add project — fcode`             |
| Pair / first-run pair   | `Pair a server — fcode`           |
| None / empty            | `fcode`                           |

Rules:

- Thread name: same resolution as `threadView` (`thread.go:33-54`): `Thread.Info.Title` from the
  open thread snapshot if non-empty, else the `ThreadSummary.Title`, else `Untitled` (the sidebar's
  fallback, `sidebar.go:124`).
- Status words and precedence match the sidebar pills (`sidebar.go:138-143`): pending request beats
  active run. Do not invent new status vocabulary; the window list should read the same as the sidebar.
- Env label is **not** included. A thread id is unique enough to the user, and the sidebar already
  groups by env. (Open question below.)
- Unknown thread (selected but not in the shell yet, e.g. during reconnect): fall back to `fcode`
  rather than `Untitled`, so a reconnect does not flash a wrong name.

Out of scope (YAGNI): macOS `SetRepresentedFile`, `SetDocumentEdited` for unsent drafts, screen-reader
`Announce` (separate 02e row), user-configurable format.

## Design

### 1. Options hook (`internal/app/app.go`)

Add next to `SetBadge`:

```go
// SetTitle names the window after what it shows. Any may be nil.
SetTitle func(title string)
```

and one main-thread field on `App`:

```go
title string // last window title set
```

Rationale for an `Options` func instead of widening the `Window` interface: tests already fake
`Window` with only `Update`/`Invalidate`; `SetBadge`/`Notify` set the precedent for OS side effects
as optional funcs. Keeps `nil` = no-op.

### 2. Derive in render, push on change (`internal/app/title.go`, new, ~40 lines)

```go
// windowTitle is the title for the page on screen. Call it on the main thread.
func (a *App) windowTitle() string
```

- Switch on `a.page`; for `pageThread` look up `a.env(a.envID)`, lock `e.mu`, find the summary in
  `e.shell.Threads` and the snapshot in `e.threads[a.threadID]`; for `pageNewThread` find the project
  in `e.shell.Projects`.
- Pure string building, no allocation beyond the result; it runs once per frame.

Call it at the top of `App.View` (after the theme block, before `a.shortcuts(c)`):

```go
if t := a.windowTitle(); t != a.title && a.opts.SetTitle != nil {
	a.title = t
	a.opts.SetTitle(t)
}
```

Why derive in `View` rather than hook mutations: the title depends on page changes (`choose`,
settings, add-project, pair), shell updates (`shellChanged`), and thread snapshot updates
(title regenerated server-side arrives on the thread stream, which only calls `Invalidate`, not
`shellChanged`). Every one of those already redraws. Hooking each mutation would be the "missing on
one path" defect AGENTS.md warns about. Cost per frame: one map lookup + a linear scan of the env's
thread summaries + string compare, and `SetTitle` fires only on change.

Lock note: `View` itself does not hold any `e.mu`; `threadView` takes it later in the frame.
`windowTitle` must take and release `e.mu` itself before `content` runs. No nested locking.

Small refactor allowed (Rule 3 — only if it removes duplication, not otherwise): the thread-name
resolution in `threadView` and the new function are the same three-step fallback. If extracting a
`threadName(e, id) string` helper (caller holds `e.mu`) keeps both readable, do it; otherwise
duplicate the six lines.

### 3. Wire it (`main.go`)

```go
SetTitle: func(t string) {
	if win != nil {
		win.SetTitle(t)
	}
},
```

`win` is assigned inside `WhenReady` before `a.Start(win)`, and the first `View` frame runs after
that, so the nil guard only matters for safety. Keep `Title: "fcode"` in `WindowOptions` as the
pre-first-frame value.

## Tests (`internal/app/title_test.go`)

Use the existing harness (`newHarness`, `h.shell`, `h.thread`, `h.click`); add a
`titles []string` field recorded by `SetTitle` in `harness.start`, same as `badges`.

Each case asserts **why** the title matters, not just the string:

1. **Follows navigation**: start with one env → pick thread "Fix login" → title is
   `Fix login — fcode`; open Settings → `Settings — fcode`; pick New thread under project →
   `New thread in <project> — fcode`. Fails if any page path is missed.
2. **Status from the shell, same precedence as the sidebar**: thread with `ActiveRunID` →
   `(running)`; same thread gains a `PendingRuntimeRequest` → `(needs you)`; run ends →
   plain. Fails if precedence diverges from the pills.
3. **Server-side rename arrives on the thread stream**: push a thread snapshot whose `Info.Title`
   differs from the summary → title uses the snapshot title. Guards the reason we derive in render.
4. **Only on change**: settle several frames with no state change → `h.titles` does not grow.
   Guards the "no per-frame OS call" performance promise.
5. **Untitled vs unknown**: summary with empty title → `Untitled — fcode`; selected id absent from
   shell → `fcode`.

Run: `vp`-free here — `cd desktop && go test ./internal/app/ -run 'Title|Notif'` plus `go vet ./...`.
(Desktop is plain Go; `vp run check:changed` covers the TS packages only. Confirm during execution.)

## Manual verification

`go tool mygo dev` against the running fcode server:

- Linux (GTK): taskbar / Alt-Tab label changes on thread switch, while a turn runs, and when an
  approval arrives. Check with `xprop -id $(xdotool getactivewindow) WM_NAME` or `wmctrl -l`.
- macOS (if available): Window menu and Mission Control show the thread name.
- Long thread title: window managers truncate; no client-side truncation needed. Confirm nothing
  breaks with a 200-char title.

## Surfaces checklist (AGENTS.md "Hit every surface")

- Entry points: every `page` value is covered by the table; title updates regardless of how the page
  was reached (sidebar, shortcuts, menu, notification click, `fcode://` link) because it is derived.
- Clients: desktop only. Mobile was removed (`565b90a3e9`); `apps/web` is out of scope.
- Providers / contracts / server: none touched.
- Reverse states: title returns to plain when the run ends or the request is answered; to `fcode`
  when nothing is selected.
- Connection modes: during disconnect the shell keeps its last data, so the title stays; unknown
  thread → `fcode`.
- Languages: desktop is English-only (02e §13), no i18n file.
- Docs: flip 02e §12 row to ✅ and add a `[x]` line in [02d](02d-desktop-features.md) if it tracks it.

## Steps

1. Add `Options.SetTitle` + `App.title`; add `title.go` with `windowTitle`.
2. Call it from `View`; wire `main.go`.
3. Add `titles` to the test harness and `title_test.go` (5 cases). Run them red first by stubbing
   `windowTitle` to return `"fcode"`, then green.
4. `go vet ./...`, `go test ./internal/app/...`.
5. Manual check on Linux.
6. Update 02e row.

Estimate: ~60 lines of code, ~120 lines of tests. One commit:
`feat(desktop): window title follows the current thread and its status`.

## Open questions

1. Include the env label when more than one server is paired (`Fix login — homelab — fcode`)?
   Default: no.
2. Status as suffix `(running)` vs a leading glyph (`● Fix login`)? Default: suffix words matching
   the sidebar pills, since glyphs render inconsistently across WMs.
