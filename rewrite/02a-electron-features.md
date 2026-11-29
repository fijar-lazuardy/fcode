# fc: Electron desktop features vs. the Go/MyGo port

Notes taken before server-plan Chunk 5 deletes `apps/desktop`. They cover only the Electron shell's
own features (main process, `preload.ts` bridge, helpers), not the web UI it renders.
Desktop plan: `02-desktop-plan.md`.

MyGo facts come from https://mygo.run/llms.txt and its pages `docs/{app,native,menus,windows,cli}.md`
and `docs/ui/{text-input,markdown}.md` (read 2026-11-28). "(index)" means the API name comes only
from the llms.txt index, so check its page before relying on it. Still **unverified**: dropping OS
files onto a native window, whether a web window loads `http://localhost`, the license, the minimum Go
version, and the exact names `ui.Split` / `ui.Tabs` / `ui.Toast`.

## 1. Drop: not needed in fc

The client never runs agents or a server, and fc has no Connect, no telemetry and no updates.

| Electron feature                                                                                                    | Where                                                              | Why it goes                                     |
| ------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ | ----------------------------------------------- |
| Local backend: spawn, pool, recovery, home owner, local env auth                                                    | `backend/*`                                                        | The server runs on the server PC under systemd  |
| Server exposure, LAN advertising, Tailscale endpoint provider                                                       | `backend/DesktopServerExposure.ts`, `tailscaleEndpointProvider.ts` | Same; the server binds its Tailscale IP itself  |
| Desktop app updates and remote server updates                                                                       | `updates/*`, `ElectronUpdater.ts`                                  | No auto-update; the fork must not pull upstream |
| Telemetry and renderer history                                                                                      | `telemetry/*`                                                      | fc sends nothing out                            |
| Clerk / T3 Connect                                                                                                  | `app/DesktopClerk.ts`                                              | Removed in server Chunk 4                       |
| SSH environments (launching a server over SSH)                                                                      | `ssh/*`                                                            | Clients reach the server over Tailscale         |
| WSL backend                                                                                                         | `wsl/*`                                                            | Windows is out of scope                         |
| Installing the `t3` CLI on PATH                                                                                     | `app/DesktopCliCommand.ts`, `DesktopCliShim.ts`                    | The CLI lives on the server                     |
| Provider OAuth callback (Codex login on the client)                                                                 | `app/CodexAuthCallback.ts`                                         | Provider logins happen on the server            |
| Login-shell PATH capture                                                                                            | `shell/DesktopShellEnvironment.ts`                                 | Only the local backend needed it                |
| Managed (enterprise) policy                                                                                         | `app/DesktopManagedPolicy.ts`                                      | Not relevant to personal use                    |
| Electron/Chromium workarounds: legacy localStorage merge, primary paste, Windows foreground focus, startup recovery | `app/*`, `electron/Windows*`                                       | They belong to Electron itself                  |
| macOS permission helper                                                                                             | `permissions/*`                                                    | Only SnapShot, speech and the mic used it       |

## 2. Needed and native in MyGo

| Electron feature                                  | Where                                                                          | MyGo API                                                                                                                                                                 | Go plan                                                                                                                         |
| ------------------------------------------------- | ------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------- |
| Pairing and saved environments, bearer token      | `settings/DesktopSavedEnvironments.ts`, `app/DesktopConnectionCatalogStore.ts` | `mygo.Secrets.Set/Get/Delete` (Keychain / libsecret; values up to 2560 bytes) for the token; a JSON file under `App.Path(mygo.PathUserData)` for the environment list    | Chunks 2, 7. **Change from the plan:** keep the token in `mygo.Secrets` instead of a 0600 file, as Electron's `safeStorage` did |
| Main window, sidebar/split layout, message list   | `window/DesktopWindow.ts`                                                      | `ui.Sidebar` (index), split view (index), `ui.List` with `FollowEnd`, `Window.Update` from goroutines                                                                    | Chunks 0, 5                                                                                                                     |
| Composer with paste                               | `pasteAsText`                                                                  | `ui.TextArea(...).Lines(1,8)`, `OnTextKey`/`ui.KeyEnter`, `OnPaste`; `mygo.Clipboard.*`                                                                                  | Chunk 5                                                                                                                         |
| Copying from messages                             | Chromium text selection                                                        | `markdown.View`/`Stream`: one selection across blocks, copy as text/HTML/Markdown; code blocks have a Copy button                                                        | Chunk 5                                                                                                                         |
| Light/dark/system theme                           | `electron/ElectronTheme.ts`, `LinuxColorScheme.ts`                             | `mygo.Theme.IsDark/OnUpdated/SetSource(ThemeSystem…)`                                                                                                                    | Chunk 7                                                                                                                         |
| App menu and shortcuts                            | `window/DesktopApplicationMenu.ts`, `onMenuAction`                             | `App.SetMenu` (macOS) / `Window.SetMenu` (Linux), `MenuItem{Accelerator:"CmdOrCtrl+N"}`                                                                                  | Chunk 7                                                                                                                         |
| Context menus                                     | `showContextMenu`                                                              | `mygo.NewMenu().Popup(win)`, `ui.ContextMenu` (index), `PopoverMenu` (index)                                                                                             | Chunk 5                                                                                                                         |
| Turn notifications, badge                         | thread notifications, `setNotificationBadge`                                   | `mygo.NewNotification(...).Show()`, `OnClick`; `App.SetBadgeCount(n)` (macOS Dock, Linux launcher). On macOS, notifications need a packaged build                        | Chunk 7 (P3)                                                                                                                    |
| Pairing deep links (a `t3://` link opens the app) | `app/DesktopWebLinks.ts`, `DesktopLinuxUrlHandler.ts`                          | `urlSchemes` in `mygo.config.ts`, `App.OnOpenURL`, plus `App.RequestSingleInstanceLock` / `OnSecondInstance` (Linux starts a second instance)                            | **Was a gap, now cheap:** add to Chunk 7                                                                                        |
| Reconnect after sleep/resume                      | `electron/ElectronPowerMonitor.ts`                                             | None needed: the ping watchdog and backoff cover it                                                                                                                      | Chunk 3                                                                                                                         |
| Open a link in the default browser                | `openExternal`                                                                 | Pure Go `xdg-open` / `open` (or a MyGo shell API if there is one)                                                                                                        | —                                                                                                                               |
| Adding a project by folder                        | `pickFolder`                                                                   | Not needed: projects are on the server, so use `filesystem.browse` with `ui.Autocomplete` (index). `mygo.Dialog.Open{Directory}` exists, but it only picks local folders | Chunk 5                                                                                                                         |
| Model picker, dialogs, spinners, toasts           | various                                                                        | `ui.Combobox`, `ui.Modal`, `ui.AlertDialog`, `ui.Spinner`, `ui.Progress`, toast (all index)                                                                              | Chunks 5–7                                                                                                                      |

## 3. Possible with MyGo, but not in the v1 plan

| Feature                                                                                       | Where                                                    | MyGo                                                                                                                                                                                                                            | Recommendation                                                                        |
| --------------------------------------------------------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| **Diff view** of agent changes                                                                | web UI diff panel                                        | `editor.DiffView` (index), `ui/editor` code editor (index)                                                                                                                                                                      | It's native, so it's a realistic v2 item instead of "out of scope"                    |
| System tray icon                                                                              | — (Electron had none)                                    | `mygo.NewTray`; Linux needs `libayatana-appindicator3`                                                                                                                                                                          | Optional                                                                              |
| **Preview browser** (the server's localhost dev pages)                                        | `preview/Manager.ts`, `LoopbackTunnel.ts`, `forwardPort` | The tunnel is pure Go: a local listener whose connections each ride a websocket to `/api/preview/tunnel`. A web window can sit beside native windows (`WindowOptions{URL}`); **unverified** whether it loads `http://localhost` | v2: Go port-forward, then a web window, or the system browser if localhost is blocked |
| Preview extras: element picking, annotations, screenshots, CDP relay, passkeys, cookie import | `preview/*` (≈25 files)                                  | Would need deep webview control; not documented                                                                                                                                                                                 | Drop                                                                                  |
| Dropping files into the composer (attachments)                                                | `getPathForFile`, `startFileDrag`, `readMedia`           | In-window drag and drop exists (`ui.Drag/Drop`, index). Dropping OS files onto a native window is **unverified** (`docs/data-transfer.md`). `Clipboard.ReadImage` exists                                                        | Attachments stay out of scope for v1                                                  |

## 4. Not doable in MyGo

| Feature                                                    | Where                                        | Why                                                                                                                                                                                                                       |
| ---------------------------------------------------------- | -------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **SnapShot**: global-shortcut region capture into a thread | `snapShot/*` (≈30 files, one per compositor) | `mygo.GlobalShortcut.Register` exists (Wayland needs the portal: KDE Plasma 6, GNOME 48+), but MyGo has no screen-capture API. You'd shell out to the xdg-desktop-portal Screenshot or `screencapture` yourself. Drop it. |
| Voice input (Apple Speech, mic)                            | `speech/AppleSpeech.ts`                      | MyGo's audio package is output only, with no mic capture. Already out of scope.                                                                                                                                           |

## Add to the desktop Chunk 0 spike

1. Load `http://127.0.0.1:<port>` in a web window next to the native window (only matters for the v2 preview).
2. Check that `mygo.Secrets` works on the target Linux desktop (needs `libsecret-1-0` and a running Secret Service).
3. Note the license and the minimum Go version from the repo.
4. Remember: clipboard, dialogs, notifications, shortcuts, tray, badge and `Theme.IsDark` panic before `App.Run`. Call them from `WhenReady`.

Native modules, the `mygo native` commands and ffi are marked Experimental, but fc doesn't need them.

## Bottom line

Everything the fc client needs from the Electron shell has a native MyGo API: secure token storage,
the window and layout, the composer with clipboard, selectable markdown, theme, menus and accelerators,
context menus, notifications and badge, and deep links with single-instance. Section 1 isn't needed.
Two features are effectively lost: SnapShot (no screen capture) and voice input (no mic capture).
The embedded preview browser can come back in v2 through a web window, if localhost loads.
Deleting `apps/desktop` in Chunk 5 loses nothing the Go plan depends on. The reference code stays in
git history (last commit with it: 331850971d).
