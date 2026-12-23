# Upstream desktop features vs. the local `desktop` client

Fresh comparison against `pingdotgg/t3code` `apps/desktop` on `main`.

- Upstream snapshot: commit `89ba000739860234ab35d78ea70b9084c81d23c7` (2026-12-01)
- Upstream source: <https://github.com/pingdotgg/t3code/tree/main/apps/desktop>
- Local source: [`desktop/`](../desktop)
- Upstream desktop renders the bundled T3 web client, so product-level web features inherited by the desktop are included.
- Auth-related and telemetry/tracking-related surfaces are excluded from scoring. See [Excluded surfaces](#excluded-surfaces).

Legend: `✅` present, `◐` partial, `❌` absent, `N/A` not applicable to the local architecture. Status is feature-level: a server capability counts only where the local client exposes it.

## Snapshot

Upstream is an Electron shell around the T3 web client. It can run a local server, manage local and remote environments, and exposes a large set of native integrations: embedded browser, SnapShots, voice input, terminal, updates, WSL/SSH, device streaming, and extensive settings.

Local `desktop` is a native Go/MyGo client with no webview. It is intentionally client-only: projects, provider CLIs, threads, and servers live on a remote fcode server. It covers the core daily loop well, but not the broader upstream desktop product.

Status as of 2026-12-13: rows below were re-checked against `desktop/`; several earlier ❌ marks were stale (agent questions, composer mentions/paste, git actions, branch compare, project validation).

Update 2026-12-20: added a read-only pull request browser (§7) — a popover on the thread header lists the project's PRs by state and opens one for its detail, checks, reviewers and labels, via `pullRequests.list`/`pullRequests.detail`.

**Local strengths:** native client with a small runtime, multiple server environments in one sidebar, reconnecting subscriptions, project/worktree thread creation, streaming chat, model and reasoning selection, approvals, agent questions, follow-up queueing, `@`/`/`/`$` composer menus, a right-side changes/files panel with branch compare, git commit/push/PR actions, OS notifications, badge counts, and a compact fixed shortcut set.

**Largest missing groups:** built-in browser, SnapShots, voice, terminal, rich file previews and editing, PR/issue pages, workflows/devices, self-updates, broad settings/customization, localization, Windows support, and host-server management.

## 1. Desktop shell, lifecycle, and window behavior

| Feature                                        | Upstream                                                                            | Local                                                                | Notes                                                                   |
| ---------------------------------------------- | ----------------------------------------------------------------------------------- | -------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| Native app architecture                        | ✅ Electron main process, sandboxed renderer, preload bridge                        | ✅ Go/MyGo native UI, no webview                                     | Different architecture; local avoids a bundled web runtime              |
| Isolated native helper processes               | ✅ Capture, accessibility, speech, and foreground helpers isolated behind deadlines | ❌                                                                   | No equivalent native helper subsystem                                   |
| Single-instance app lock                       | ✅                                                                                  | ✅                                                                   | A second launch focuses or restores the existing window                 |
| Custom URL scheme and app activation           | ✅ General app activation, web links, browser links, thread links                   | ◐ `fcode://` handling is limited to app activation and link handling | No general thread/browser deep-link router                              |
| Startup splash and loading progress            | ✅                                                                                  | ❌                                                                   | Local opens directly into the app                                       |
| Startup and renderer recovery                  | ✅ Renderer reload/recovery, startup recovery, shutdown coordination                | ◐ Connection recovery exists; no renderer or app-startup recovery    | Local reconnects and resubscribes streams                               |
| Persistent window bounds and maximized state   | ✅                                                                                  | ❌                                                                   | No saved window geometry                                                |
| Quit confirmation and quit hold                | ✅ Configurable quit confirmation and renderer quit hold                            | ◐ Standard quit closes sessions; no confirmation flow                | Local has clean session shutdown                                        |
| Fullscreen synchronization                     | ✅ Native window, HTML fullscreen, and renderer state sync                          | ❌                                                                   |                                                                         |
| Trackpad scroll boundary signaling             | ✅                                                                                  | ❌                                                                   |                                                                         |
| Native context menus                           | ✅ Rich app and image context menus                                                 | ◐ Platform text-field menus only                                     | No custom app context-menu layer                                        |
| Spell checker language control                 | ✅                                                                                  | ❌                                                                   |                                                                         |
| Open external links                            | ✅ Controlled internal/external routing                                             | ✅ Links open in the system browser (MyGo markdown default)          | No explicit external-link routing                                       |
| Drag files into the app                        | ✅ File drag and media read                                                         | ❌                                                                   | Local attachments use a picker only                                     |
| Paste as plain text / Linux primary paste      | ✅                                                                                  | ❌                                                                   |                                                                         |
| Native folder, favicon, and theme-file pickers | ✅                                                                                  | ◐ Image picker plus server-side project path browser                 | No generic local folder or theme picker                                 |
| Open OS permission settings                    | ✅                                                                                  | ❌                                                                   |                                                                         |
| Application menu completeness                  | ✅ App, File, Edit, View, Window, Help                                              | ◐ App, File, Edit, Thread, Window                                    | No View/Help menus, update commands, or developer tools                 |
| Reload, force reload, developer tools          | ✅                                                                                  | ❌                                                                   |                                                                         |
| Window zoom and actual-size controls           | ✅                                                                                  | ❌                                                                   |                                                                         |
| Configurable keyboard shortcuts                | ✅ Keybinding settings and `keybindings.json`                                       | ❌ Fixed shortcuts                                                   | Local: new thread, focus composer, stop, next/previous thread, settings |
| Command palette                                | ✅                                                                                  | ❌                                                                   |                                                                         |
| Full keyboard workspace focus                  | ✅ Including `F6` navigation                                                        | ❌                                                                   |                                                                         |
| Screen-reader window title and announcements   | ✅                                                                                  | ❌                                                                   |                                                                         |

## 2. Environments, local host, and connectivity

| Feature                                         | Upstream                                                       | Local                                                    | Notes                                                    |
| ----------------------------------------------- | -------------------------------------------------------------- | -------------------------------------------------------- | -------------------------------------------------------- |
| Embedded local server                           | ✅ Starts and manages a local T3 server by default             | ❌ Client-only                                           | Local always connects to an existing server - no need    |
| Multiple saved environments                     | ✅ Connection catalog with metadata                            | ✅ Multiple connected servers                            | Local lists environments in one sidebar                  |
| Environment labels and last-connected state     | ✅                                                             | ◐ Server label and live connection state                 | No full catalog UI                                       |
| Automatic reconnect and stream resume           | ✅                                                             | ✅ Exponential backoff, stream reopening, resubscription |                                                          |
| Connection state banner and retry               | ✅                                                             | ✅ Ready, offline, version-mismatch, connecting          | Auth-state details are outside this comparison           |
| Local network exposure mode                     | ✅ Local-only or network-accessible                            | ❌                                                       | Server exposure is managed outside this client - no need |
| Tailscale Serve and advertised endpoints        | ✅                                                             | ◐ Client can connect to a server over Tailscale          | No Serve or endpoint management - no need                |
| SSH host discovery and environment tunnel       | ✅                                                             | ❌                                                       | no need                                                  |
| WSL backend, distro selection, WSL-only mode    | ✅                                                             | ❌                                                       | no need                                                  |
| Linked environments and load balancing          | ✅ Peer environments, route selection, load-balancing controls | ❌                                                       | no need                                                  |
| Preview port forwarding and loopback tunnel     | ✅                                                             | ❌                                                       | no need                                                  |
| Login-shell environment capture                 | ✅                                                             | ❌                                                       | no need                                                  |
| Power keep-awake and background-service control | ✅                                                             | ❌                                                       | no need                                                  |
| Database migration progress                     | ✅                                                             | ❌                                                       | no need                                                  |
| Remote server updates                           | ✅                                                             | ❌                                                       | no need                                                  |
| Host process ownership and recovery             | ✅                                                             | ❌                                                       | no need                                                  |

## 3. Projects and workspaces

| Feature                                                   | Upstream | Local                                                          | Notes                              |
| --------------------------------------------------------- | -------- | -------------------------------------------------------------- | ---------------------------------- |
| Project list across environments                          | ✅       | ✅ Grouped by project and environment                          |                                    |
| Add a project by server-side path                         | ✅       | ✅ Server filesystem browser and path suggestions              |                                    |
| Project default model                                     | ✅       | ✅                                                             |                                    |
| New thread in a project                                   | ✅       | ✅ Toolbar, sidebar button, and `Cmd/Ctrl+N`                   |                                    |
| Thread in the project root                                | ✅       | ✅                                                             |                                    |
| Thread in a new worktree                                  | ✅       | ✅ Project folder or New worktree                              |                                    |
| Choose a worktree base branch                             | ✅       | ✅ Local branch list with default/current selection            |                                    |
| Scratch thread without a project                          | ✅       | ❌                                                             |                                    |
| Multi-repo project folders                                | ✅       | ❌                                                             |                                    |
| External folders, submodules, custom worktree layouts     | ✅       | ❌                                                             |                                    |
| Worktree cleanup and branch naming settings               | ✅       | ❌                                                             |                                    |
| Project settings for scripts, repositories, and icon      | ✅       | ❌                                                             |                                    |
| Project favicon                                           | ✅       | ❌                                                             |                                    |
| Pin, archive, favorite, group, sort, and drag projects    | ✅       | ❌                                                             | Local sorts projects by title      |
| Project grouping overrides                                | ✅       | ❌                                                             |                                    |
| Checked-in `t3.json` setup/dev/settle scripts and actions | ✅       | ❌                                                             |                                    |
| Project path duplicate/validation handling                | ✅       | ✅ Full-path check, duplicate-root check, missing-folder error | Local server remains authoritative |

## 4. Threads, sidebar, and navigation

| Feature                                        | Upstream                                                      | Local                                                                                                                                         | Notes                                                              |
| ---------------------------------------------- | ------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| Project/thread sidebar                         | ✅                                                            | ✅                                                                                                                                            |                                                                    |
| Thread status indicators                       | ✅ Running, needs input, unread, and other states             | ◐ Running and needs-you pills                                                                                                                 | No unread state                                                    |
| Thread sorting                                 | ✅ Sort/grouping settings                                     | ✅ Per project: Working / open / collapsed Settled groups; rows show provider, branch, PR and relative time ([06](06-sidebar-thread-list.md)) | No sort/grouping settings                                          |
| Thread rename                                  | ✅                                                            | ✅                                                                                                                                            | Sidebar menu, header ⋯, app menu                                   |
| Pin/unpin thread                               | ✅                                                            | ✅                                                                                                                                            | Pinned rows sort first; no drag reorder                            |
| Archive/unarchive thread                       | ✅                                                            | ✅                                                                                                                                            | Unarchive lives in Settings; archive blocked while a turn runs     |
| Settle and reopen thread                       | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Snooze/unsnooze thread                         | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Delete thread                                  | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Search and filter threads                      | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Unread-since-last-visit marker                 | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Find in thread                                 | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Back/forward navigation and reopen closed view | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Saved views                                    | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Side threads                                   | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Linked threads and relationships               | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Thread details panel                           | ✅ Linked PRs, issues, and relationships; usage excluded here | ❌                                                                                                                                            |                                                                    |
| Regenerate title                               | ✅                                                            | ❌                                                                                                                                            | Local generates a first-line title and server-side title on launch |
| Copy thread reference                          | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Undo and checkpoint actions                    | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Drag to reorder                                | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Thread history and cached revisit              | ✅                                                            | ◐ Server history plus an eight-thread in-memory cache                                                                                         | No navigation history                                              |
| Jump to latest                                 | ✅                                                            | ✅                                                                                                                                            |                                                                    |
| Next/previous thread shortcut                  | ✅                                                            | ✅ `Ctrl+Tab` and `Ctrl+Shift+Tab`                                                                                                            |                                                                    |
| Command palette thread navigation              | ✅                                                            | ❌                                                                                                                                            |                                                                    |
| Destructive-action confirmations               | ✅ Configurable                                               | ❌                                                                                                                                            |                                                                    |

## 5. Chat timeline and agent control

| Feature                                           | Upstream                                                     | Local                                                                        | Notes                                        |
| ------------------------------------------------- | ------------------------------------------------------------ | ---------------------------------------------------------------------------- | -------------------------------------------- |
| Streaming assistant messages                      | ✅                                                           | ✅ Streaming Markdown                                                        |                                              |
| User message bubbles                              | ✅                                                           | ✅                                                                           |                                              |
| Base Markdown rendering                           | ✅                                                           | ✅                                                                           |                                              |
| Tables, Mermaid, HTML renders, image zoom, LaTeX  | ✅ Rich rendering and inline apps                            | ◐ Tables and display math render; no Mermaid, HTML renders, or image zoom    |                                              |
| Expandable work log and tool-call rows            | ✅ Collapsible details, visibility controls, background work | ◐ One-line summaries with status; file_change/checkpoint rows open the diff  | Local maps many turn item types to summaries |
| Zen/work-log visibility modes                     | ✅                                                           | ❌                                                                           |                                              |
| Proposed-plan cards                               | ✅ Interactive plan cards                                    | ◐ Summary row for proposed plans                                             |                                              |
| Approval cards                                    | ✅                                                           | ✅ Allow once, allow for session, decline                                    |                                              |
| Answer agent questions                            | ✅ Rich question answers                                     | ✅ Rich question cards: options, multi-select, custom answer, submit/dismiss |                                              |
| Attach files while answering questions            | ✅                                                           | ❌                                                                           |                                              |
| Queue a follow-up while a turn runs               | ✅                                                           | ✅ Queue-after-active                                                        |                                              |
| Edit or steer a queued message                    | ✅                                                           | ❌                                                                           |                                              |
| Stop the active turn                              | ✅                                                           | ✅ `Cmd/Ctrl+.` and composer Stop                                            |                                              |
| Permission modes                                  | ✅ Supervised, Auto-accept edits, Auto, Full access          | ❌ Client launches with full access and has no mode control                  |                                              |
| Switch model mid-thread                           | ✅                                                           | ✅                                                                           |                                              |
| Reasoning, fast mode, and select options          | ✅                                                           | ✅ Reasoning levels, Fast, additional select options                         |                                              |
| Searchable provider/model picker                  | ✅                                                           | ✅ Provider tabs, search, shortcuts, favorites omitted                       | Local has no favorite/starred models         |
| Subagent creation and management                  | ✅ Cards, timeline, stop/archive behavior                    | ◐ Subagent items render as one-line summaries                                | No subagent controls or timeline             |
| Delegate to linked environments                   | ✅                                                           | ❌                                                                           |                                              |
| Checkpoint markers                                | ✅                                                           | ✅ Checkpoint rows show file counts and open the thread diff                 |                                              |
| Revert/undo to checkpoint                         | ✅                                                           | ❌                                                                           |                                              |
| Side chats from a thread                          | ✅                                                           | ❌                                                                           |                                              |
| Portable context handoff across provider switches | ✅                                                           | ◐ Server behavior may apply; no dedicated UI                                 |                                              |
| Activity log                                      | ✅ Dedicated inspectable log                                 | ◐ Timeline summaries only                                                    |                                              |
| Citations and selection toolbar                   | ✅                                                           | ❌                                                                           |                                              |
| Thread error and provider-status banners          | ✅                                                           | ✅ Connection and send/model errors                                          |                                              |
| Timeline minimap                                  | ✅                                                           | ❌                                                                           |                                              |

## 6. Composer and attachments

| Feature                                                      | Upstream | Local                                                                                          | Notes       |
| ------------------------------------------------------------ | -------- | ---------------------------------------------------------------------------------------------- | ----------- |
| Multiline composer                                           | ✅       | ✅ Two to ten lines, auto-growing                                                              |             |
| Enter to send, Shift+Enter for newline                       | ✅       | ✅                                                                                             |             |
| Per-thread draft while switching threads                     | ✅       | ✅ In-memory                                                                                   |             |
| Draft survives restart                                       | ✅       | ✅                                                                                             |             |
| Image attachment via picker                                  | ✅       | ✅ PNG, JPEG, GIF, WebP up to 10 MB each                                                       |             |
| Paste images                                                 | ✅       | ✅ Clipboard PNG paste attaches (up to 10 MB)                                                  |             |
| Drag and drop files                                          | ✅       | ❌                                                                                             |             |
| Non-image attachments and documents                          | ✅       | ❌                                                                                             | Images only |
| Question-answer attachments                                  | ✅       | ❌                                                                                             |             |
| File `@` mentions                                            | ✅       | ✅ `@` file picker over the workspace, plus model mentions                                     |             |
| Thread/model mentions                                        | ✅       | ◐ Model mentions via `@`; no thread mentions                                                   |             |
| PR references with `#`                                       | ✅       | ❌                                                                                             |             |
| Slash-command menu                                           | ✅       | ✅ Provider slash commands plus built-in `/model`                                              |             |
| Skill menu                                                   | ✅       | ✅ `$` skill menu for invocable provider skills                                                |             |
| Rich editor: code blocks, language picker, list continuation | ✅       | ✅ Styled Markdown source, language picker, list continuation; marks stay visible               |             |
| Stash drafts                                                 | ✅       | ❌                                                                                             |             |
| Queue follow-up while active                                 | ✅       | ✅                                                                                             |             |
| Steer/edit queued message                                    | ✅       | ❌                                                                                             |             |
| Send in background and send-and-new-thread variants          | ✅       | ❌                                                                                             |             |
| Runtime-mode toggle                                          | ✅       | ❌                                                                                             |             |
| Prompt-length and send preflight checks                      | ✅       | ❌                                                                                             |             |
| Favorite models and Show more                                | ✅       | ❌                                                                                             |             |
| Voice dictation                                              | ✅       | ❌                                                                                             |             |

## 7. Files, diffs, source control, and terminal

| Feature                                                                                            | Upstream                                                               | Local                                                                                                                              | Notes                                                                                                                                                                                                                                                                                                          |
| -------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Turn diff panel                                                                                    | ✅                                                                     | ✅                                                                                                                                 | Expandable diffs in file_change and checkpoint turn items                                                                                                                                                                                                                                                      |
| Per-thread/branch diff and commit views                                                            | ✅                                                                     | ✅ Changes panel: working-tree, thread, and branch-compare diffs (02i)                                                             | Changes panel diffs (working tree and thread) in 02i                                                                                                                                                                                                                                                           |
| File tree for changed files                                                                        | ✅                                                                     | ✅                                                                                                                                 | Changes panel file list with stats and comment buttons (02i)                                                                                                                                                                                                                                                   |
| Inline review comments                                                                             | ✅                                                                     | ◐ File-level comment buttons in the panel; click-line-to-comment dropped with the editor diff viewer                               | Click diff lines to comment with file:line reference                                                                                                                                                                                                                                                           |
| Diff layout, whitespace, collapse options                                                          | ✅                                                                     | ◐ Unified editor diff with folded context; no whitespace toggle or side-by-side                                                    | Whitespace toggle, expand/collapse, collapsible file sections                                                                                                                                                                                                                                                  |
| Revert/undo to a checkpoint                                                                        | ✅                                                                     | ❌                                                                                                                                 | no need                                                                                                                                                                                                                                                                                                        |
| Workspace file browser                                                                             | ✅                                                                     | ✅                                                                                                                                 | Files view in the changes panel (02i): lazy workspace tree with read-only viewer                                                                                                                                                                                                                               |
| Right-side changes panel beside chat                                                               | ✅                                                                     | ✅                                                                                                                                 | Changes panel (02i): working-tree/thread diffs, folded context, resize, width resets to 420 on restart (persistence needs 02g)                                                                                                                                                                                 |
| Workspace file tree explorer                                                                       | ✅                                                                     | ✅                                                                                                                                 | Files view in the changes panel (02i): lazy tree, ignored dimmed, read-only viewer + Open on server                                                                                                                                                                                                            |
| File editor                                                                                        | ✅                                                                     | ❌                                                                                                                                 | no need for now                                                                                                                                                                                                                                                                                                |
| Rich file previews: PDF, Office, notebooks, fonts, audio, CSV, Mermaid                             | ✅                                                                     | ❌                                                                                                                                 | no need for now                                                                                                                                                                                                                                                                                                |
| Open workspace files in remote editors                                                             | ✅                                                                     | ✅                                                                                                                                 | Open on server from the file viewer in the changes panel (02i)                                                                                                                                                                                                                                                 |
| Integrated terminal                                                                                | ✅ Per-thread terminals, splits, scrollback, custom shell, fish config | ❌                                                                                                                                 | no need                                                                                                                                                                                                                                                                                                        |
| Project scripts and run actions                                                                    | ✅                                                                     | ❌                                                                                                                                 |                                                                                                                                                                                                                                                                                                                |
| Git commit, push, and create PR from a thread                                                      | ✅                                                                     | ✅ Commit, push, create PR (and stacked variants) from the git popover                                                             |                                                                                                                                                                                                                                                                                                                |
| Forge integrations: GitHub, GitLab, Forgejo/Gitea, Bitbucket, Azure DevOps, GitCafe, Cursor Origin | ✅                                                                     | ◐ PR creation via the server's source-control provider; no account management in the client                                        |                                                                                                                                                                                                                                                                                                                |
| Issue integrations: Linear and Jira                                                                | ✅                                                                     | ◐ Issue browser popover (list/detail + comment/create/setState/edit/labels/assignees + comment pagination) + Settings connect/bind | Server-side: Linear pre-existing; **Jira Cloud driver added** (`packages/issue-tracker-jira`, `rewrite/03`). Desktop: tracker-generic issue browser with comment/create/state/field-edit/label/assignee writes, older-comment paging + connect/bind in Settings (`rewrite/04`); reactions, templates not built |
| PR list, detail, checks, reviews, labels, reviewers, stacks                                        | ✅                                                                     | ◐ PR browser popover: list by state, detail with checks, reviewers, labels, branches, body                                         | List/detail/checks/reviewers/labels via `pullRequests.list`/`.detail`; no review submission, stack view, or inline PR diff                                                                                                                                                                                     |
| Link a PR to a thread and watch it                                                                 | ✅                                                                     | ◐ The thread's linked PR shows in the git badge (set server-side on PR creation); no manual link/watch                             | Linking/watching is server-driven on `create_pr`; no client-initiated link or watch control                                                                                                                                                                                                                    |

### Right-side changes panel and file explorer

Upstream has a panel docked on the right of the chat. It stays open while you scroll and send messages, and it has two views.

**Changes view.** A list of changed files. Each row shows the file's icon, its path and its `+N -N` counts, and the list totals the lines added and removed. Clicking a file opens its diff in the same panel:

- the file header can be collapsed and has a copy-path button
- old and new line numbers are shown, with added lines highlighted
- unchanged lines are folded into "N unmodified lines" bars that expand in place
- syntax highlighting follows the file's language
- the panel scrolls on its own, so the chat keeps its position

**File explorer view.** The whole workspace as a folder tree, not only the changed files:

- folders collapse and expand lazily, and the open/closed state is kept while the panel stays open
- folders are listed before files, sorted by name
- gitignored entries such as `node_modules` are shown dimmed
- file-type icons by extension, including dotfiles
- clicking a file opens it in the same viewer as the diffs

**What fcode has today.** The right panel in [changespanel.go](../desktop/internal/app/changespanel.go) is a resizable, toggleable split beside the chat (see [02i](02i-changes-panel.md); width resets to 420 on restart until 02g window bounds land). Changes lists the working tree's or this thread's files, and a file opens its diff with old/new gutters, tints and folded context. Files lazy-loads the workspace tree through `projects.listEntries`, dims ignored entries, and opens files read-only through `projects.readFile` (with "Open on server"). The inline git card keeps only Actions (commit/push/PR). Still missing versus upstream: a collapsible diff header with copy-path and side-by-side diffs.

## 8. Built-in browser

| Feature                                                 | Upstream                                     | Local | Notes   |
| ------------------------------------------------------- | -------------------------------------------- | ----- | ------- |
| Browser panel beside chat                               | ✅                                           | ❌    | no need |
| Browser tabs create/close                               | ✅                                           | ❌    | no need |
| Navigate, back, forward, refresh, hard reload, stop     | ✅                                           | ❌    | no need |
| Find in page                                            | ✅                                           | ❌    | no need |
| Browser zoom and reset                                  | ✅                                           | ❌    | no need |
| Viewport presets and rotation                           | ✅ Freeform, fill, phone, and tablet presets | ❌    | no need |
| Browser appearance and audio mute                       | ✅                                           | ❌    | no need |
| Browser profiles                                        | ✅                                           | ❌    | no need |
| Link target and search-engine settings                  | ✅                                           | ❌    | no need |
| Floating preview window                                 | ✅                                           | ❌    | no need |
| Element picker                                          | ✅                                           | ❌    | no need |
| Annotation drawing and send-to-composer                 | ✅ Voice annotations too                     | ❌    | no need |
| Browser screenshot capture                              | ✅                                           | ❌    | no need |
| Screen recording with key/mouse overlays and frame rate | ✅                                           | ❌    | no need |
| Picture-in-picture browser                              | ✅                                           | ❌    | no need |
| Browser DevTools                                        | ✅                                           | ❌    | no need |
| Clear cache and cookies                                 | ✅                                           | ❌    | no need |
| Agent browser access and Take control                   | ✅                                           | ❌    | no need |
| Local native tabs vs. remote streamed browser host      | ✅                                           | ❌    | no need |
| Preview tunnel and loopback port forwarding             | ✅                                           | ❌    | no need |
| T3 Code as macOS default browser                        | ✅                                           | ❌    | no need |
| Open HTML files in the app                              | ✅                                           | ❌    | no need |

## 9. SnapShots

| Feature                                                          | Upstream                                                  | Local | Notes   |
| ---------------------------------------------------------------- | --------------------------------------------------------- | ----- | ------- |
| Capture a window into the active draft                           | ✅                                                        | ❌    | no need |
| Include app name, window title, and accessibility text           | ✅ Optional                                               | ❌    | no need |
| Configurable global shortcut                                     | ✅ Modifier pairs on macOS/Windows, key chords on Linux   | ❌    | no need |
| Sound, flash, and animation options                              | ✅                                                        | ❌    | no need |
| Permission and setup flows                                       | ✅ macOS Screen Recording/Accessibility, Windows, Wayland | ❌    | no need |
| GNOME extension support                                          | ✅                                                        | ❌    | no need |
| KDE Plasma 6 capture helper                                      | ✅                                                        | ❌    | no need |
| Hyprland/Omarchy config preview and apply                        | ✅                                                        | ❌    | no need |
| Niri config preview, validation, and apply                       | ✅                                                        | ❌    | no need |
| Screenshot-portal and manual-window fallback                     | ✅ Other Wayland desktops                                 | ❌    | no need |
| Pending capture, animation destination, and acknowledgement flow | ✅                                                        | ❌    | no need |

## 10. Voice and speech

| Feature                                      | Upstream                         | Local | Notes   |
| -------------------------------------------- | -------------------------------- | ----- | ------- |
| Dictation button and shortcut                | ✅                               | ❌    | no need |
| Tap/hold/auto shortcut modes                 | ✅                               | ❌    | no need |
| Transcribe on environment, local, or cloud   | ✅                               | ❌    | no need |
| Apple Speech local transcription             | ✅ macOS 26+ helper              | ❌    | no need |
| Local transcription model configuration      | ✅ Backend, GPU/CPU, idle unload | ❌    | no need |
| Streaming transcription                      | ✅                               | ❌    | no need |
| Language selection and translate-to-English  | ✅                               | ❌    | no need |
| Custom words and project/device dictionaries | ✅                               | ❌    | no need |
| Silence filtering and filler-word removal    | ✅                               | ❌    | no need |
| Transcript cleanup with a text model         | ✅                               | ❌    | no need |
| Microphone priority list and testing         | ✅                               | ❌    | no need |
| Start/stop spoken text from the app menu     | ✅ macOS Speech menu             | ❌    | no need |

## 11. Devices, automation, and extension surfaces

| Feature                                                                  | Upstream                                  | Local                                                                                    | Notes   |
| ------------------------------------------------------------------------ | ----------------------------------------- | ---------------------------------------------------------------------------------------- | ------- |
| iOS Simulator streaming                                                  | ✅                                        | ❌                                                                                       | no need |
| Android emulator and physical Android devices                            | ✅                                        | ❌                                                                                       | no need |
| SSH device hosts                                                         | ✅                                        | ❌                                                                                       | no need |
| Simlock device pools                                                     | ✅                                        | ❌                                                                                       | no need |
| Scheduled tasks                                                          | ✅ List, run now, delete                  | ❌                                                                                       |         |
| Workflows page                                                           | ✅ Definitions, runs, questions, subjects | ❌                                                                                       |         |
| Workflow schedules                                                       | ✅                                        | ❌                                                                                       |         |
| Workflow webhooks                                                        | ✅                                        | ❌                                                                                       |         |
| Workflow issue/PR triggers                                               | ✅                                        | ❌                                                                                       |         |
| Workflow concurrency pools, retries, pause/resume                        | ✅                                        | ❌                                                                                       |         |
| MCP server settings                                                      | ✅                                        | ❌                                                                                       |         |
| Skill visibility settings                                                | ✅                                        | ❌                                                                                       |         |
| Text-generation models for titles, commits, PR descriptions, and cleanup | ✅                                        | ◐ Source-control writer model picker in the git popover; no title/cleanup model settings |         |
| Prompt links and shareable prefilled drafts                              | ✅                                        | ❌                                                                                       |         |
| HTML render dialogs and interactive MCP apps                             | ✅                                        | ❌                                                                                       | no need |

## 12. Notifications, attention, and app identity

| Feature                                     | Upstream | Local                             | Notes                         |
| ------------------------------------------- | -------- | --------------------------------- | ----------------------------- |
| OS notification on turn completion/failure  | ✅       | ✅ When the window is not focused |                               |
| OS notification for approval/question       | ✅       | ✅                                |                               |
| Click notification to open thread           | ✅       | ✅                                |                               |
| Badge count for waiting threads             | ✅       | ✅ Where the platform supports it | Local counts pending requests |
| In-app notifications                        | ✅       | ❌                                |                               |
| Notification mode and per-event settings    | ✅       | ❌                                |                               |
| Clear notifications on activation           | ✅       | ✅                                |                               |
| Dock/taskbar badge                          | ✅       | ✅ `SetBadgeCount`                |                               |
| Window title reflects current thread/status | ✅       | ✅                                |                               |
| Screen-reader announcements                 | ✅       | ❌                                |                               |
| Keep awake / power controls                 | ✅       | ❌                                |                               |

## 13. Appearance, localization, and accessibility

| Feature                                                  | Upstream                          | Local                                                           | Notes |
| -------------------------------------------------------- | --------------------------------- | --------------------------------------------------------------- | ----- |
| System/light/dark appearance                             | ✅                                | ✅                                                              |       |
| Built-in theme choices                                   | ✅                                | ❌ Only system/light/dark                                       |       |
| Custom palettes, CSS, theme files, and background images | ✅                                | ❌                                                              |       |
| Per-environment themes                                   | ✅                                | ❌                                                              |       |
| Font family, font size, and contrast controls            | ✅                                | ◐ Follows system text scale; no app controls                    |       |
| Chat width and HTML preview width                        | ✅                                | ◐ Fixed 780-wide content column                                 |       |
| Timestamp format and word wrap                           | ✅                                | ❌                                                              |       |
| LaTeX/math rendering                                     | ✅ Opt-in                         | ◐ Display math blocks render as selectable TeX; no typeset math |       |
| Panel animations and glass opacity                       | ✅                                | ❌                                                              |       |
| UI/product localization                                  | ✅ Ten translated locales         | ❌ English only                                                 |       |
| Keybinding editor                                        | ✅                                | ❌                                                              |       |
| Full keyboard focus navigation                           | ✅                                | ❌                                                              |       |
| Screen-reader support                                    | ✅ Announcements and window title | ❌                                                              |       |
| About/version information                                | ✅ In-app About                   | ◐ System About role                                             |       |
| Open-source license notices                              | ✅                                | ❌                                                              |       |
| Managed policy controls                                  | ✅                                | ❌                                                              |       |

## 14. Updates, CLI, packaging, and platforms

| Feature                                       | Upstream                                                                           | Local                                                          | Notes                                                                |
| --------------------------------------------- | ---------------------------------------------------------------------------------- | -------------------------------------------------------------- | -------------------------------------------------------------------- |
| Desktop self-update                           | ✅ Stable and nightly tracks                                                       | ❌                                                             |                                                                      |
| Check for updates from menu                   | ✅                                                                                 | ❌                                                             |                                                                      |
| Download/install update and restart countdown | ✅                                                                                 | ❌                                                             |                                                                      |
| Release notes                                 | ✅                                                                                 | ❌                                                             |                                                                      |
| Update all: desktop, servers, providers       | ✅                                                                                 | ❌                                                             |                                                                      |
| Remote server updates                         | ✅                                                                                 | ❌                                                             | no need                                                              |
| Provider update controls                      | ✅                                                                                 | ❌                                                             |                                                                      |
| Install/uninstall `t3` CLI shim               | ✅                                                                                 | ❌                                                             |                                                                      |
| Add CLI to PATH                               | ✅                                                                                 | ❌                                                             |                                                                      |
| macOS application support                     | ✅                                                                                 | ✅                                                             | Local README documents copied `.app`                                 |
| Linux application support                     | ✅                                                                                 | ✅ GTK 3                                                       |                                                                      |
| Windows application support                   | ✅                                                                                 | ❌                                                             |                                                                      |
| Linux URL handler registration                | ✅                                                                                 | ✅ Installer registers `fcode://`                              |                                                                      |
| macOS default-browser registration            | ✅                                                                                 | ❌                                                             |                                                                      |
| Package formats                               | ✅ DMG, NSIS, AppImage; distribution also covers deb, Homebrew, winget, scoop, AUR | ◐ deb, rpm, tarball, and macOS `.app`                          | Local build scripts currently target Linux amd64 and macOS universal |
| Intel/ARM architecture coverage               | ✅ Multiple macOS, Windows, and Linux architectures                                | ◐ Linux amd64 and macOS universal in documented build commands |                                                                      |
| Database migration/upgrade UX                 | ✅ Progress and recovery                                                           | ❌                                                             |                                                                      |
| Startup crash recovery                        | ✅                                                                                 | ❌                                                             |                                                                      |

## 15. Settings coverage

| Settings area                    | Upstream                                                       | Local                                                                                       | Notes                                          |
| -------------------------------- | -------------------------------------------------------------- | ------------------------------------------------------------------------------------------- | ---------------------------------------------- |
| Appearance and themes            | ✅ Extensive                                                   | ✅ Theme only                                                                               | System/light/dark                              |
| Chat and composer defaults       | ✅                                                             | ❌                                                                                          |                                                |
| Sidebar and layout               | ✅                                                             | ❌                                                                                          |                                                |
| Notifications                    | ✅                                                             | ❌                                                                                          | OS notifications are always on while unfocused |
| Keybindings                      | ✅                                                             | ◐ Read-only shortcut help                                                                   | No remapping                                   |
| Providers and models             | ✅ Full configuration; authentication excluded here            | ◐ Read-only provider/model discovery in pickers, plus the git popover's writer-model picker | No provider settings                           |
| Environments and server exposure | ✅ Exposure, connections, and updates; auth mechanics excluded | ◐ Server list and connection status                                                         | Auth mechanics and sharing excluded            |
| Projects                         | ✅                                                             | ❌                                                                                          |                                                |
| Browser                          | ✅                                                             | ❌                                                                                          | no need                                        |
| Voice                            | ✅                                                             | ❌                                                                                          | no need                                        |
| SnapShots                        | ✅                                                             | ❌                                                                                          | no need                                        |
| Source control and issues        | ✅                                                             | ◐ Git commit/push/PR actions; no issue-tracker settings                                     |                                                |
| Maintenance and updates          | ✅                                                             | ❌                                                                                          |                                                |
| About and licenses               | ✅                                                             | ◐ System About only                                                                         |                                                |
| Labs and beta features           | ✅                                                             | ❌                                                                                          |                                                |
| Managed policy                   | ✅                                                             | ❌                                                                                          |                                                |

## Excluded surfaces

These upstream and local areas are intentionally not scored because they concern authentication/authorization or telemetry/tracking:

- Account and provider sign-in, auth callbacks, sessions, pairing, device revocation, guest/shared access, passkeys, and link authorization.
- Secrets and credential stores.
- Product analytics, telemetry publishers, renderer history, crash/usage diagnostics, tracing, and observability.
- Token/cost usage tracking, quota telemetry, and usage dashboards.

## Bottom line

The local client has credible parity on the core loop: connect to multiple servers, see projects and threads, start work in the root or a worktree, stream messages, choose models and reasoning, approve tool use, queue follow-ups, stop runs, and receive OS notifications. It also has a solid reconnect/resubscribe layer and a native lightweight footprint.

It is not a like-for-like replacement for the upstream desktop app. Diffs and basic git actions (commit/push/PR) are now in, so the main product gaps are the embedded browser workflow, SnapShots, voice input, terminal, rich previews/editing and PR/issue pages, device/workflow automation, self-updates and host management, broad preferences/localization, and Windows support.
