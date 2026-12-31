# 04 — Desktop issue UI (Jira-first)

Status: **in progress (2026-12-21)**

## Why

The server already speaks a full, tracker-generic issue protocol over the websocket
(`issues.*`, `issueTrackers.*`) and the Jira Cloud driver (see [03](03-jira-cloud-tracker.md))
is registered. Mobile consumes it; the **desktop client has no issue UI at all**. This adds one,
client-only — no server or contract change. The user runs Jira Cloud (not Linear), so Jira is the
first-class case, but everything here is tracker-generic (driven by `issueTrackers.list` /
`issues.list` payloads), so Linear and any future standalone tracker light up for free.

## Server RPCs already available (no change needed)

Connect / bind (server-scoped, called on an `Env`):

- `issueTrackers.list` → `IssueTrackerConnectionList` — `trackers[]` (descriptor + connected +
  account + scopes), `bindings` (projectId → binding).
- `issueTrackers.connect` ← `{tracker, token|null}` — `token` is the packed Jira credential
  `site | email | token`; `null` disconnects.
- `issueTrackers.bindProject` ← `{projectId, binding|null}` — bind a project to a scope (project
  key), or unbind.

Browse / write (project-scoped):

- `issues.list` ← `{state, involvement?, projectId, limit, sort?, query?, cursors?}` →
  `IssueListResult` (`entries[]`, `trackers[]`, `errors[]`, `nextCursors`, `viewers`).
- `issues.detail` ← `IssueRef {projectId, tracker, host?, scope, key}` → `IssueDetail`.
- `issues.comments`, `issues.create`, `issues.comment`, `issues.update`, `issues.setState`.

## Plan

Mirror the read-only PR browser (`pullrequests.go`) exactly — same `later`/`backend.Call` loading,
same popover-from-a-thread-header-badge shape.

1. **Icon.** Add Lucide `circle-dot` as `iconCircleDot` (issues).
2. **Issue browser** (`issues.go`): per-project `issuePanel`; `issues.list` with a state filter
   (Open/All/Closed) and an involvement filter (All/Assigned/Authored); `issues.detail` for one
   issue → body (markdown), state, labels, assignees, comments, events. Read-only in this step.
   Badge + popover beside the PR badge in the thread header.
3. **Settings → Issue trackers** section (`settings.go` + a helper): per `Env`, list trackers from
   `issueTrackers.list`; a connect field (the packed credential, a password input) + Connect /
   Disconnect; per connected tracker, bind each of the env's projects to one of its scopes.
4. **Writes** (follow-up step): add-comment, create, setState from the browser, gated on
   `capabilities` + `viewerPermissions` from the detail payload.
5. Tests mirroring `pullrequests_test.go`; `go build` + `go test`.

## Deviations / scope

- Jira-first but tracker-generic: no Jira-specific code in the desktop client; it renders whatever
  the payloads say.
- **Not visually exercised in the running Electron app** in this environment — built against the
  proven PR-browser pattern and Go tests. A real-app pass is the gating follow-up, same as the
  driver's live-site pass.

## Done (2026-12-21)

All steps (1–4) landed.

- **Icon:** `desktop/internal/app/icons/circle-dot.svg` + `iconCircleDot` (Lucide).
- **Issue browser:** `desktop/internal/app/issues.go` — `issuePanel` per project, state
  (Open/All/Closed) + involvement (All/Assigned/Authored) filters, `issues.list` / `issues.detail`,
  detail with body (markdown), state badge, assignees, labels, comments, activity. Read-only.
  Badge mounted beside the PR badge in the thread header (`thread.go`).
- **Settings → Issue trackers:** `desktop/internal/app/issuesettings.go` — per-env
  `issueTrackers.list`; per tracker a password credential field + Connect / Disconnect
  (`issueTrackers.connect`); per connected tracker, bind each project to a scope via a popover
  picker / unbind (`issueTrackers.bindProject`). Wired into `settingsView` (`settings.go`), struct
  fields on `App` (`app.go`).
- **Writes (step 4):** in `issues.go` — add-comment (a `TextArea` + Comment button), setState (the
  state badge becomes a picker of the issue's `states`), and create (a "New issue" composer in the
  list view with a scope picker). Each gated on the `capabilities` + `viewerPermissions` + `writable`
  the detail payload carries; create is offered when `issues.list` reports reachable `scopes`. Each
  write refreshes the issue / reloads the list on success.
- **Field edits (step 4b):** title/body edit mode (Edit button → inputs → Save, via `issues.update`),
  and label/assignee pickers backed by `issues.candidates` (checkable lists, Apply writes the whole
  set; assignees write the candidate `id`). Gated on `edit` / `labels` / `assignees` capabilities +
  viewer permissions.
- **Comment pagination (step 4c):** the detail seeds a `commentsCursor`; when non-null a "Load older
  comments" button pages `issues.comments` and appends the older page, retiring the control once the
  conversation is whole (cursor null). A fresh detail load / post-write refresh resets the cursor.
- **Tests:** `desktop/internal/app/issues_test.go` — list+detail render & payloads, involvement
  requery, comment+setState, create, field-edit + candidates, comment pagination, and
  connect/bind/unbind payloads. `go test ./...` → **153 passed**; `go build ./...`, `go vet`, `gofmt`
  clean. The detail render test runs a fully-`writable` payload, so every write control is render-proven.

### Still open

- **Not visually exercised in the running Electron app** in this environment — built on the proven
  PR-browser pattern + Go render-smoke snapshots. A real-app pass is the gating follow-up.
- Not done (deliberately out of scope): reactions (Jira driver reports `reactions:false`), templates
  (`templates:false`), multi-scope listing beyond the bound scope.
