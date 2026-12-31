# 02g — Remember window size, position, and maximized state

**Done, more simply than planned.** MyGo now remembers window bounds itself (`WindowOptions.StateKey`), so `desktop/main.go` sets that and none of the code below was written. One difference: full screen is restored too. On X11, the window gets taller by its title bar once after it was resized or maximized; Wayland is exact.

Source row: [02e §1](02e-upstream-desktop-features.md#1-desktop-shell-lifecycle-and-window-behavior),
"Persistent window bounds and maximized state — ❌ No saved window geometry".

## Why this one

After the window title (02f, shipped in `e65de4de32`), this is the next smallest ❌ row:

- Only `desktop/main.go` and one new file in `package main` change. Nothing in `internal/app`, the server, or the wire contracts.
- MyGo v0.10.0 already has what this needs (`window.go`):
  - `Bounds()` / `SetBounds(Rectangle)`, `IsMaximized()`, `IsMinimized()`, `IsFullScreen()`, `Maximize()`
  - `OnResize`, `OnMove`, `OnMaximize`, `OnUnmaximize`, `OnClose`
  - `WindowOptions.Hidden` plus `Show()`, so the window can be placed before it appears
  - `Screen.Displays()`, which gives each display's `WorkArea`
- `Quit` closes every window first (`app.go:192`), so `OnClose` runs for both closing the window and quitting the app. That gives one place to save.

Other candidates I looked at and set aside: drag files into the app (`OnFileDrop` exists, but it touches the attachment model, the composer, and the image checks), window zoom, external-link routing, and thread rename/archive/delete (those need server calls, confirmations, and a way back).

## Behavior

- On launch, the window opens at the size and position it had when it was last closed, and maximized if it was maximized then.
- First launch, a missing file, or an unreadable file: the window opens as it does today (1100×760, centered).
- If the saved rectangle no longer fits any connected display (a monitor was unplugged, or the resolution changed), keep the saved size clamped to the primary display's work area and center the window.
- Full screen is not restored. The size from before full screen is used instead. (Upstream Electron does the same, and coming back in full screen surprises people.)
- Minimized is not restored. The size from before minimizing is used.
- **Wayland:** a window can't read or set its own position there (`internal/linux/window.go:493`, `architecture.md:401`). Size and maximized state are restored. Position stays wherever the compositor puts the window. MyGo reports X and Y as 0 on Wayland, and 0,0 already means "centered", so this needs no special code.

## Design

### Where the code goes

A new file, `desktop/window.go` in `package main`, about 70 lines.

The reason for `package main`: window geometry is part of the OS window shell, like `notify` and `appMenu` already in `main.go`. `internal/app` never sees `*mygo.Window` and only gets functions through `Options`. That stays true.

The data goes in its own file, `window.json` in the user data directory, next to `settings.json` and `credentials.json`. The reason for a separate file: `settings.json` belongs to `app.prefs`, which rewrites the whole file on every theme change (`savePrefs`, `settings.go:36`). Writing to it from `main` as well would let one writer overwrite the other's data. Upstream also keeps window state separate from settings.

```go
type windowState struct {
	X, Y, Width, Height int
	Maximized           bool
}
```

The four numbers are the window's normal (not maximized) rectangle. That way, un-maximizing after a restart returns to the right size.

### Functions

```go
// loadWindowState reads path; ok is false for a missing or bad file.
func loadWindowState(path string) (s windowState, ok bool)

// saveWindowState writes path atomically (temp file + rename), 0o600.
func saveWindowState(path string, s windowState) error

// placeWindow fits saved bounds onto the displays' work areas: it keeps the
// rectangle if enough of it is on some display, else centers the clamped
// size on the first (primary) display. Pure; no MyGo calls.
func placeWindow(s windowState, work []mygo.Rectangle) mygo.Rectangle
```

The rule for "enough of it is on some display": a 100×100 square of the window's top edge must sit inside some work area. That keeps the title bar reachable to grab and drag. This is the usual check, and it's cheap.

Sizes are always clamped to at least `MinWidth`/`MinHeight` (480×360), so a bad file can never produce a window too small to see.

### Tracking the normal rectangle

When the window is maximized, `Bounds()` returns the maximized rectangle. So the normal rectangle has to be kept in memory as it changes:

```go
var normal mygo.Rectangle
track := func() {
	if !win.IsMaximized() && !win.IsMinimized() && !win.IsFullScreen() {
		normal = win.Bounds()
	}
}
win.OnResize(track)
win.OnMove(track)
win.OnClose(func(*mygo.CloseEvent) {
	_ = saveWindowState(path, windowState{normal..., Maximized: win.IsMaximized()})
})
```

These callbacks run on the main thread, so `normal` needs no lock. The file is written once, at close. Writing it on every resize event would mean disk writes while the user drags, and a write at close already covers everything except a crash. Losing the last geometry change in a crash is acceptable.

Edge case: if the user goes full screen from a maximized window and then quits, `IsMaximized()` may be false. That is acceptable: the window then reopens at its normal size.

### Restoring the window (`main.go`, inside `WhenReady`)

```go
statePath := filepath.Join(dir, "window.json")
win = mygo.NewWindow(mygo.WindowOptions{ /* today's options */, Hidden: true })
if s, ok := loadWindowState(statePath); ok {
	win.SetBounds(placeWindow(s, workAreas()))
	if s.Maximized {
		win.Maximize()
	}
}
win.Show()
```

The window is created hidden and placed before it shows, so there's no visible jump from the centered default to the saved spot. Keep `Width: 1100, Height: 760` in the options as the first-launch size.

**Restore with `SetBounds`, not `WindowOptions.Width/Height`.** On X11, `Bounds()` includes the window manager's frame (`architecture.md:393`), but `WindowOptions.Width/Height` don't. Saving `Bounds()` and passing it back as `Width/Height` would make the window grow by the frame size on every launch. `Bounds()` and `SetBounds()` use the same measure, so saving one and restoring with the other doesn't drift. The manual test below checks this.

`workAreas()` maps `mygo.Screen.Displays()` to their `WorkArea`. The primary display comes first, which `placeWindow` depends on.

## Tests (`desktop/window_test.go`)

`placeWindow` and the load/save pair are pure functions, so they can be tested without a display. Each test is named for the failure it prevents:

1. **Round-trip**: save then load returns the same state. If this breaks, the window doesn't come back where it was.
2. **Missing or corrupt file**: `ok` is false and nothing panics. The first launch, or a hand-edited file, must not stop the app from opening.
3. **Saved rectangle on a monitor that's gone** (x=3000 with one 1920-wide display): the result is centered on the primary display, with the size kept. Without this, the window opens where nobody can see it.
4. **Saved size larger than the work area**: it's clamped to fit.
5. **Tiny or zero size from a bad file**: it's clamped to 480×360.
6. **Mostly visible, but the top edge is off-screen** (negative Y): treated as off-screen. Without this, the title bar can't be grabbed.
7. **Second display** (saved on display 2, which is still connected): kept exactly. Restoring must not pull every window back to the primary display.

Run with `cd desktop && go test . && go vet ./...`. Check during the work whether `vp run check:changed` covers the Go module. It probably doesn't.

## Manual verification

Use `go tool mygo dev`. The checks below are for Linux; this session runs on a TTY, so the window manager in use (X11 or Wayland) depends on how the user starts the app.

- Move and resize the window, quit with `Ctrl+Q`, relaunch: same place, same size. **Relaunch three times** and confirm the size doesn't grow by the frame each time.
- Maximize, quit, relaunch: opens maximized. Un-maximize: goes back to the earlier normal size.
- Close with the window manager's close button instead of quitting: same result (also saved through `OnClose`).
- Edit `window.json` to `"X": 9000`: opens centered on the primary display.
- Delete `window.json`: opens at 1100×760, centered.
- Wayland, if available: the size is restored and the position is left to the compositor.
- macOS, if available: same checks. `Bounds` there has no X11 frame, so drift shouldn't happen.

## Surfaces checklist (AGENTS.md "Hit every surface")

- **Entry points:** every way the window closes goes through `OnClose`: window-manager close, the `Quit` role, `Ctrl/Cmd+Q`, and SIGTERM (quits like `Quit`, `app.go:581`).
- **Clients:** desktop only. Mobile was removed; `apps/web` is out of scope.
- **Providers, contracts, server:** not touched.
- **Reverse states:** maximized ↔ normal both round-trip. A way to reset is deleting `window.json`. There's no UI for that (YAGNI), but upstream has none either.
- **Connection modes:** not affected.
- **Languages:** no new user-facing text.
- **Docs:** change the 02e §1 row to ✅ (with a note that position isn't restored on Wayland), and tick it in [02d](02d-desktop-features.md) if 02d lists it.

## Steps

1. Add `window.go` with `windowState`, load/save (atomic), and `placeWindow`.
2. Write `window_test.go` with the 7 cases. Check they fail against a stub `placeWindow` that returns `s` unchanged, then make them pass.
3. In `main.go`: create the window with `Hidden`, restore, `Show`, and add the track/save listeners.
4. Run `go vet ./...` and `go test ./...` in `desktop/`.
5. Run the manual checks above, especially the three-relaunch drift check.
6. Update the 02e row.

Estimate: about 70 lines of code, about 20 lines in `main.go`, and about 120 lines of tests. One commit: `feat(desktop): remember window size, position and maximized state`.

## Open questions

1. Should the position be restored at all? Size plus maximized gives most of the value, and skipping position removes `placeWindow`'s display checks entirely, which is roughly half the code and tests. Default: restore it, because X11 and macOS support it and a window that ignores where you left it feels broken.
2. Save on close only (default), or also with a debounce while the window is being resized, so a crash keeps the latest geometry? Default: close only.
