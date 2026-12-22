# fcode desktop: T3 web features to port or drop

Taken from the T3 web app source in git history (`git show 4d6764b5c9^:apps/web/src/...`). The server on
this branch still has almost all of the backend for these features.

How to use this file: tick `[x]` on the items you want implemented. Leave the rest unticked.
Each item has my first-pass verdict: **K** = keep, **M** = maybe/later, **D** = drop.
**Not needed for now** = decided against; not planned.

## Already in the Go client

- [x] Thread list, streaming markdown messages, Stop, approval cards
- [x] Model + effort picker, image attachments (paperclip)
- [x] New thread: project folder / new worktree + base branch
- [x] Settings: theme, servers/pairing, paired devices + revoke
- [x] Shortcuts (Cmd+N, Cmd+L, Cmd+., Ctrl+Tab, Cmd+,), app menu
- [x] Notifications + badge, `fcode://` deep links

## 1. Threads and chat timeline

- [x] **K** Answer an agent's question (`user_input`)
- [ ] **K** Work log / tool-call rows, collapsed "background work" details
- [ ] **K** Proposed-plan cards (plan mode)
- [ ] **K** Queued messages: queue while a turn runs, edit or "steer" a queued message
- [ ] **M** Find in thread (Cmd+F)
- [ ] **M** Timeline minimap, "unread since last visit" marker
- [ ] **M** Mermaid diagrams, tables, zoomable images in messages (tables + display-math blocks land; Mermaid/zoom do not)
- [ ] **M** HTML render dialog (`html_render` output)
- [ ] **M** Citations + selection toolbar (quote or comment on assistant text)
- [ ] **M** Subagent / child-thread bar, child-thread approvals
- [ ] **M** Side threads and linked threads
- [ ] **M** Thread details panel (usage, linked PRs and issues, relationships)
- [x] **K** Thread actions: rename, archive/unarchive, pin
- [ ] **M** Thread actions: regenerate title, undo, settle, snooze/unsnooze, copy reference
- [ ] **M** Provider status / thread error banners

## 2. Composer

- [x] **K** File @-mentions (project file picker)
- [x] **K** Skill and model mentions
- [ ] **K** Rich editor: code blocks with a language picker, list continuation
- [x] **K** Slash/command menu
- [ ] **K** Draft per thread (survives switching threads or a restart)
- [ ] **M** Stash drafts (stash menu)
- [ ] **K** Runtime mode / "Full access" toggle
- [ ] **K** Paste images and drop files (paste lands; drag-and-drop does not)
- [ ] **M** Send variants: send in background, send and start a new thread
- [ ] **M** Usage-limit banners, prompt length check
- [ ] **M** Favorite models (star) and "Show more" in the model picker
- [ ] **D** Voice dictation (MyGo can't capture the mic)

## 3. Sidebar and navigation

- [ ] **K** Command palette (threads, projects, themes, add project)
- [ ] **M** Project folders/groups, drag to reorder
- [ ] **M** Pinned threads section
- [ ] **M** Project favicons / icons
- [ ] **M** Back/forward history, reopen closed view
- [ ] **M** Saved views
- [ ] **M** Search across project contents
- [ ] **M** Thread status indicators (running, needs input, unread) — running/needs-you pills land; unread does not

## 4. Diffs and checkpoints

- [x] **K** Diff panel per turn or per thread, with a file tree
- [ ] **Not needed for now** Revert / undo to a checkpoint

## 5. Git and source control

- [x] **M** Git actions: commit, push, create PR from a thread
- [ ] **M** Branch picker in the thread toolbar (branch badge + compare base picker; no checkout/switch)
- [ ] **M** Source-control accounts (GitHub only, if any)
- [ ] **D** Other forges (GitLab, Bitbucket, Forgejo, Azure, etc.)

## 6. Pull requests page

- [ ] **M** Link a PR to a thread / show it on the thread (`PR #N` shown in the git popover after creation)
- [ ] **D** Full PR page: list, filters, detail tabs, review comments, checks, labels, reviewers, stacks

## 7. Issues page

- [ ] **M** Start a thread from an issue ("triage")
- [ ] **D** Issue list and detail, Linear integration

## 8. Terminal

- [ ] **Not needed for now** Terminal drawer per thread, with splits (a big job in MyGo)
- [ ] **M** Project scripts (run buttons in the toolbar)

## 9. Files

- [x] **M** File browser / explorer pane
- [x] **M** Read-only source preview with syntax highlighting
- [ ] **K** Rich previews: PDF, Office, notebooks, fonts, audio, CSV, Mermaid files

## 10. Preview browser

- [ ] **M** Open a server dev page (port forward + system browser or a web window)
- [ ] **D** Embedded browser extras: device toolbar, recording, annotations, find, zoom, CDP

## 11. Device panel

- [ ] **D** iOS/Android simulators streamed into the app

## 12. Workflows and scheduled tasks

- [ ] **M** Scheduled tasks: list, run now, delete
- [ ] **D** Workflows page (definitions editor, runs feed)

## 13. Usage

- [x] **M** Usage limits page (per provider) — see [07](07-usage-limits.md)
- [ ] **D** Full usage page: tokens/cost charts by day/week/month, price overrides

## 14. Settings

- [x] **K** Providers: show installed provider instances and models (read-only)
- [ ] **M** Providers: add/configure instances, auth from the client
- [ ] **K** Chat/thread defaults (default model, runtime mode, etc.)
- [ ] **K** Notification settings (which events notify)
- [x] **K** Archived threads page (with unarchive)
- [ ] **M** Worktrees layout + branch naming
- [ ] **M** Keybindings editor
- [ ] **M** Project settings: scripts, icon, repositories
- [ ] **M** Snooze presets
- [ ] **M** Thread title instructions / text generators (source-control writer model only)
- [ ] **M** Secrets (1Password etc.)
- [ ] **M** Storage / maintenance / diagnostics pages
- [ ] **M** About page (version, open-source licenses)
- [ ] **D** Appearance extras: custom themes, CSS editor, font picker, contrast
- [ ] **D** Connections / linked environments / load balancing (one server)
- [ ] **D** SnapShot, Voice, Browser import, Labs/Beta
- [ ] **D** Connect/Clerk, guest links, ChatGPT sharing, telemetry export, updates

## 15. Misc

- [ ] **K** Connection status indicator (connected / reconnecting / auth required)
- [ ] **M** Confirm dialogs for destructive actions (archive, delete, revert)
- [ ] **D** Server/provider update toasts, slow-RPC and host-freeze toasts
- [ ] **D** "Use in another app" (MCP for other clients), GitHub star prompt, onboarding/welcome
