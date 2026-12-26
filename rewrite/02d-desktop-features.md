# fcode desktop: T3 web features to port or drop

Taken from the T3 web app source in git history (`git show 4d6764b5c9^:apps/web/src/...`). The server on
this branch still has almost all of the backend for these features.

How to use this file: `[x]` means it is in the Go client. An unticked item with a note is partly done.
Last checked on 2026-12-24.
Each item has my first-pass verdict: **K** = keep, **M** = maybe/later, **D** = drop.
**Not needed for now** = decided against; not planned.

## Already in the Go client

- [x] Thread list, streaming markdown messages, Stop, approval cards
- [x] Model + effort picker, image attachments (paperclip)
- [x] New thread: project folder / new worktree + base branch
- [x] Settings: theme, servers/pairing, paired devices + revoke
- [x] Shortcuts (Cmd+K, Cmd+F, Cmd+N, Cmd+L, Cmd+., Ctrl+Tab, Cmd+,), app menu
- [x] Notifications + badge, `fcode://` deep links

## 1. Threads and chat timeline

- [x] **K** Answer an agent's question (`user_input`)
- [x] **M** Answer an agent's secret and link requests (typed values and pairing codes; no 1Password references, no minted codes)
- [x] **K** Work log / tool-call rows that open to their details — see [09](09-work-log.md) (steps between two messages can fold into one line, off by default; live command output, tool-result images, and links from subagent, notification, created-thread, and fork rows land)
- [x] **K** Proposed-plan cards (plan mode) — see [10](10-permission-and-plan-mode.md)
- [x] **K** Queued messages: queue while a turn runs; edit, reorder, remove, resume or "steer" one — see [08](08-queued-messages.md)
- [x] **M** Find in thread, Cmd+F (user and assistant messages; not tool output)
- [ ] **M** Timeline minimap, "unread since last visit" marker (marker lands; minimap does not)
- [x] **M** Mermaid diagrams, tables, zoomable images in messages (also display math as its source; no links, pictures or math within diagrams)
- [x] **M** HTML render output (`html_render`: a card that opens the page in the browser, not inline; `send_to_user` messages read as the agent's own)
- [x] **M** Citations + selection toolbar (quote or comment on assistant text; clicking a sent quote does not go to its source, and plans cannot be quoted)
- [x] **M** Subagent / child-thread bar, child-thread approvals and questions, and Stop button (for app-owned subagents, side chats, and stoppable Claude native/workflow subagents, in both the child-thread bar and header)
- [ ] **M** Side threads and linked threads (side chats start from the thread menu, the palette or selected text, and open in the main view; `/side` and `/btw`, opening beside the thread, adding a side chat to its thread's message, and linked servers' threads do not land)
- [x] **M** Thread details panel (context, limits, linked PRs and issues, parent and forks; a card rather than a panel, and it does not say which sections to show)
- [x] **K** Thread actions: rename, archive/unarchive, pin
- [x] **M** Thread actions: regenerate title, undo, settle, snooze/unsnooze, copy reference, mark unread, delete (undo is a button on the toast, with no shortcut)
- [x] **M** Provider status / thread error banners

## 2. Composer

- [x] **K** File @-mentions (project file picker)
- [x] **K** Skill and model mentions
- [x] **K** Rich editor: code blocks with a language picker, list continuation (Markdown marks stay visible; code is not monospaced, as MyGo's text area has one font)
- [x] **K** Slash/command menu
- [x] **K** Draft per thread, text and attached files (survives switching threads and a restart)
- [x] **M** Stash drafts (stash menu)
- [x] **K** Runtime mode / "Full access" toggle — see [10](10-permission-and-plan-mode.md)
- [x] **K** Attach any file: pick, paste, or drop anywhere on the window or with an answer to a question (paperclip only); files can go without a text, uploads show “2 of 5” and can be cancelled, a pasted text over the message limit becomes a file (no progress within a file, no preview of files that are not images, no turning that file back into text)
- [x] **M** Send variants: send in background, send and start a new thread
- [x] **M** Usage-limit banners (from 90% used), prompt length check
- [x] **M** Favorite models (star) and "Show more" for older models in the model picker (also follows hidden models and their order; no editing of those)
- [ ] **D** Voice dictation (MyGo can't capture the mic)

## 3. Sidebar and navigation

- [x] **K** Command palette, Cmd+K (threads, projects, themes, settings, add project, message text; picks do not teach the server's ranking)
- [ ] **M** Project folders/groups, drag to reorder (folding a project, sorting by name, activity or hand from the menu, and Show more land, kept per device; grouping one repository's projects, sorting by creation, and dragging do not)
- [x] **M** Pinned threads section (all projects and servers, order changed from the menu; no dragging)
- [x] **M** Project favicons / icons (sidebar only; an icon picked by name shows as a folder in its color, and a changed favicon shows after a restart)
- [x] **M** Back/forward history (no reopening of a closed view, as nothing is closed)
- [ ] **M** Saved views (built-in sidebar filters for needs you, running, unread, and has a pull request, plus next-waiting jump, land across projects and servers; custom saved views, combined filters, archived threads in filters, and saving the active filter across restarts do not)
- [x] **M** Multi-select bulk thread actions (Cmd/Ctrl+click, Shift+click, keyboard selection, bulk lifecycle actions across servers, partial-failure re-selection, and batch undo; snooze presets come from the first selected thread's server, and dragging selected rows does not land)
- [x] **M** Search across project contents (in the Files view, from a thread only; result lines have no syntax colors)
- [x] **M** Thread status indicators (running, needs input, unread) — see [06](06-sidebar-thread-list.md)

## 4. Diffs and checkpoints

- [x] **K** Diff panel per turn or per thread, with a file tree
- [ ] **Not needed for now** Revert / undo to a checkpoint

## 5. Git and source control

- [x] **M** Git actions: commit, push, create PR from a thread
- [x] **M** Branch picker in the thread toolbar (switch and create from the git card; no moving a thread to another worktree, or checking out a pull request)
- [ ] **M** Source-control accounts (GitHub only, if any)
- [ ] **D** Other forges (GitLab, Bitbucket, Forgejo, Azure, etc.)

## 6. Pull requests page

- [x] **M** Link a PR to a thread / show it on the thread (link and unlink in the thread details)
- [x] PR browser in the thread header: list, state and author filters, detail, checks, comments, reviews, merge/close — see [05](05-pr-review-actions.md)
- [x] Line comments, review threads, editing labels and reviewers, fix in thread (stacks are left out)

## 7. Issues page

- [x] **M** Start a thread from an issue
- [x] Issue browser in the thread header: list, detail, comments, create, edit; tracker setup in Settings — see [04](04-desktop-issue-ui.md)

## 8. Terminal

- [ ] **Not needed for now** Terminal drawer per thread, with splits (a big job in MyGo)
- [x] **M** Project scripts (a run menu, with output in the changes panel; no typing or opening their preview page; the project settings edit them)

## 9. Files

- [x] **M** File browser / explorer pane
- [x] **M** Read-only source preview with syntax highlighting
- [ ] **K** Rich previews: PDF, Office, notebooks, fonts, audio, CSV, Mermaid files (images, Markdown, Mermaid files, CSV/TSV, notebooks, PDFs via trimmed PDFium/wazero, and pure-stdlib `.docx`/`.xlsx` land; `.pptx`, legacy `.doc`/`.xls`/`.ppt`, fonts, audio, and video stay download cards)

## 10. Preview browser

- [x] **M** Open a server dev page (in the system browser, through a forward on this computer's loopback; no web window, no typing a port, no links in the output of an agent's own commands)
- [ ] **D** Embedded browser extras: device toolbar, recording, annotations, find, zoom, CDP

## 11. Device panel

- [ ] **D** iOS/Android simulators streamed into the app

## 12. Workflows and scheduled tasks

- [x] **M** Scheduled tasks: list, run now, pause, delete, open the thread (no creating or editing; an agent does that)
- [ ] **D** Workflows page (definitions editor, runs feed)

## 13. Usage

- [x] **M** Usage limits page (per provider) — see [07](07-usage-limits.md)
- [x] **D** Cost and token charts over 24 hours, 7 days and 30 days, by provider and model
- [ ] **D** Price overrides editor

## 14. Settings

- [x] Settings menu in T3's groups, with a page per topic (Appearance, Keybindings, Source control & issues, Servers, Paired devices)
- [x] **K** Providers: show installed provider instances and models (read-only)
- [x] **M** Providers: add/configure instances, auth from the client (status, on/off, name, program path, home folder, driver options, environment variables and keys, custom models, models shown and their order, ACP registry browsing/install, per-project on/off overrides, sign-in by link, code or key; accent color, installing or updating a CLI from Providers, and sign-ins that need a terminal do not)
- [x] **K** Chat/thread defaults (default model and permission mode, per server and per project with reset to follow server)
- [x] **K** Notification settings (which events notify)
- [x] **K** Archived threads page (with unarchive)
- [ ] **M** Worktrees layout + branch naming (branch naming and automatic cleanup land per server, with per-project cleanup overrides and custom rules; the folder, layout commands, submodules, and running a cleanup or reading its report do not)
- [x] **M** Keybindings editor (kept on this computer, as the commands are not the server's; a script's shortcut is edited in its script form and saved on the server, showing inactive `when`-guarded rules without dropping them; sending in the background and the model numbers are fixed; `[`, `]`, `;` and similar keys cannot be recorded, because MyGo has no name for them)
- [ ] **M** Project settings: scripts, icon, repositories (rename, per-project default model/permissions/worktree cleanup overrides, scripts with icon, preview URL, auto-open preview and server-synced shortcut, importing scripts from `t3.json`, editing the server's default scripts under Settings → Threads, and removing a project land; the project icon, tracked folders, and an embedded preview browser do not)
- [x] **M** Snooze presets (used in the menu and palette, with a custom time, and edited in Settings)
- [ ] **M** Thread title instructions / text generators (instructions, the model for generated text, and auto-settle land; text generators and a model's reasoning level do not)
- [ ] **M** Secrets (1Password etc.)
- [x] **M** Storage / maintenance / diagnostics pages (one Maintenance page: database size, cleanup, provider CLI versions and updates, processes, recent errors, a report to copy; no sizes of attachments and worktrees, for which there is no RPC, no shrinking of the database, usage over time, slow spans or updating the server itself)
- [x] **M** About page (version, open-source licenses)
- [x] **M** Display options: zoom, 12 or 24 hour times, word wrap, folded tool activity (kept on the device; fields to type a time in follow the system, a fold covers the steps between two messages rather than a whole turn, and hiding tool calls or changing the chat width is left out)
- [ ] **D** Appearance extras: custom themes, CSS editor, font picker, contrast
- [ ] **D** Connections / linked environments / load balancing (one server)
- [ ] **D** SnapShot, Voice, Browser import, Labs/Beta
- [ ] **D** Connect/Clerk, guest links, ChatGPT sharing, telemetry export, updates

## 15. Misc

- [x] **K** Connection status indicator (a banner while connecting, offline, or when pairing is needed)
- [ ] **M** Confirm dialogs for destructive actions (delete asks; archive does not)
- [ ] **D** Server/provider update toasts, slow-RPC and host-freeze toasts
- [ ] **D** "Use in another app" (MCP for other clients), GitHub star prompt, onboarding/welcome
