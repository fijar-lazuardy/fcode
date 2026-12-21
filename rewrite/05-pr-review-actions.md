# 05 — Desktop PR review actions

Status: **done (2026-12-21)**

## Why

The desktop PR browser ([02i](02i-changes-panel.md) era, `pullrequests.go`) was read-only: list +
detail (body, checks, reviewers, labels). The issue browser ([04](04-desktop-issue-ui.md)) already
has the full write loop. This closes the gap on the PR side, client-only — the server already speaks
every RPC (`pullRequests.activity`, `.comment`, `.submitReview`, `.runAction`), so no server or
contract change.

## What landed (`desktop/internal/app/pullrequests.go`)

Gating mirrors the mobile client exactly (`apps/mobile/src/features/pull-requests`):

- **Conversation.** `pullRequests.activity` loads alongside the detail; its comments render as a
  timeline (author + a kind tag for reviews/line comments + body markdown). Supplementary: an
  activity error leaves the detail intact.
- **Add a comment.** `pullRequests.comment`, gated on `capabilities.comment && viewerPermissions.comment`.
- **Review.** `pullRequests.submitReview` with the verdicts in
  `capabilities.review.verdicts ∩ viewerPermissions.verdicts` (only while the PR is open), optional
  body, `expectedHeadSha` from the detail. Approve is the primary button; a plain `comment` review
  needs a body.
- **Actions.** `pullRequests.runAction` for merge / close / reopen / ready / draft, each gated on
  `capabilities.actions ∩ viewerPermissions.actions` plus the per-action state rules (merge needs
  open + not draft + not conflicting + an allowed method; reopen needs closed; etc.). Merge sends
  `expectedHeadSha`; with more than one allowed method (`mergeMethods ∩ mergeCapabilities`) it opens
  a method picker, otherwise merges with the only method.

Every write refreshes the detail + activity on success. Writes surface errors inline; the header
shows a spinner while one is in flight.

## Tests

`pullrequests_test.go` — a fully-writable detail renders the conversation, comment box, review
composer and the merge/close controls (and the verdict buttons once the composer opens); comment /
review / merge / close writes send the PR identity, the viewer's input and the expected head SHA,
then refresh. `go test ./...` → **155 passed**; `go build`, `go vet`, `gofmt` clean.

### Deliberately out of scope (follow-ups)

- Editing reviewers (`requestReviewers` / `reviewerCandidates`) and labels (`setLabels` /
  `labelCandidates`) — the detail shows both read-only, as the issue browser edits its own.
- Inline (per-line) review comments, review-thread replies/resolution, reactions, comment editing,
  auto-merge, stacks, update-branch.
- **Not visually exercised in the running Electron app** in this environment — built on the proven
  issue-browser write pattern + Go render-smoke snapshots. A real-app pass is the gating follow-up.
