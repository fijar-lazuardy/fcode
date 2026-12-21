# 03 — Jira Cloud issue tracker (server driver)

Status: **server driver implemented** (2026-12-21). Decisions locked: **Jira Cloud only** (no
Server/Data Center), **option-1 auth-packing** (three values in the one connect field).

## Done (2026-12-21)

New package `packages/issue-tracker-jira`, registered in `apps/server/src/issue/IssueTrackerRegistry.ts`
(`STANDALONE_TRACKERS = [LinearDriver.make, JiraDriver.make]`). No contract or client change.

- `src/shared/issueUrl.ts` — `jira` kind, `/browse/<KEY>` and `/jira/.../issues/<KEY>` URL parse.
- `src/server/credential.ts` — splits the packed `site | email | token`, normalises the site.
- `src/server/adf.ts` — ADF↔markdown (headings, marks, links, lists, code, quotes, mentions, emoji).
- `src/server/JiraApi.ts` — REST v3 client: Basic auth (built-in `HttpClientRequest.basicAuth`),
  per-call credential read, 401/403→unauthenticated, 404→not-found, 429→rate-limited (`Retry-After`).
- `src/server/JiraIssueTracker.ts` — the `StandaloneIssueTrackerApi`: probe, viewer, JQL list,
  detail (ADF body, inline comments, changelog events, workflow states from transitions), paged
  comments, create (Task issue type, ADF body), update, comment, setState (via transitions),
  listCandidates (global labels + assignable users).
- Tests: `adf.test.ts`, `credential.test.ts`, `JiraIssueTracker.test.ts` (fake REST backend).
  **15 passing**; package typechecks clean; `apps/server` typecheck and `issue` tests still green.

### Deviations from the sketch below (honest scoping)

- **`linkedPullRequests: false`.** The dev-status endpoint is an undocumented, unstable surface;
  deferred rather than shipped untested. (Sketch had it `true`.)
- **Body read from the `description` ADF field directly** via `adfToMarkdown`, not from
  `renderedFields` HTML — cleaner and avoids an HTML→markdown pass. `markdownToAdf` is still the
  lossy wrap documented below; a faithful inline round-trip remains a follow-up.
- **`involvement: "mentioned"`** has no JQL equivalent, so it widens to
  `(assignee = me OR reporter = me)` with a code comment; assigned/authored/all are exact.
- **Not yet exercised against a live Jira site** — only against recorded fixtures. A real-site pass
  (auth, JQL dialect, ADF edge cases, transition names) is the natural next step before calling it
  shippable.

Adds Jira as a standalone issue tracker alongside Linear. The wire contracts, server service
layer, and mobile connect UI are already generic over standalone trackers; this is a new
self-contained package plus one registry line. The desktop Go client has no issue-tracker UI yet
and is **out of scope here** (tracked separately — see §7 of `02e-upstream-desktop-features.md`).

## Why this is cheap to wire

- A tracker `kind` is a branded free string (`IssueTrackerKind.make("jira")`), not a closed enum.
  No contract change, no wire change, no client change to register a new tracker.
- The only wiring edit:
  ```ts
  // apps/server/src/issue/IssueTrackerRegistry.ts
  const STANDALONE_TRACKERS = [LinearDriver.make, JiraDriver.make];
  ```
- Everything else mirrors `packages/issue-tracker-linear` file-for-file.

## Auth-packing (locked: option 1)

The connect flow offers a single `token` field (`IssueTrackerConnectInput.token`). Jira Cloud needs
three values: **site URL**, **account email**, **API token** → combined as HTTP Basic
`base64(email:token)` against the site URL.

First cut packs all three into the one field, delimited, and the driver splits them:

```
acme.atlassian.net | me@acme.com | ATATT3xFfGF0...
```

- `credential.label`: something like `"Site · email · API token"`.
- `credential.helpUrl`: `https://id.atlassian.com/manage-profile/security/api-tokens`.
- Parse leniently: trim parts, tolerate `https://` prefix / trailing slash on the site, validate
  shape and fail `probeCredential` with a clear message if any part is missing.
- No contract or UI change. Can be promoted to real `baseUrl`/`email` fields later if the single
  paste proves annoying; deferred until the desktop connect UI exists anyway.

## Package shape — `packages/issue-tracker-jira`

Mirror `issue-tracker-linear`, but REST (no GraphQL, so no `graphqlgen` codegen step):

| Linear file                          | Jira equivalent            | Job                                                 |
| ------------------------------------ | -------------------------- | --------------------------------------------------- |
| `server/driver.ts`                   | same                       | provide the API client into the tracker (~12 lines) |
| `server/LinearIssueTracker.ts`       | `JiraIssueTracker.ts`      | implement the `StandaloneIssueTrackerApi`           |
| `server/LinearApi.ts` (+ `.graphql`) | `JiraApi.ts`               | HTTP client over Jira REST v3 + Basic auth          |
| `shared/issueUrl.ts`                 | same                       | parse/brand `…atlassian.net/browse/ENG-123`         |
| `server/LinearIssueTracker.test.ts`  | `JiraIssueTracker.test.ts` | fixtures-based, mirror Linear's                     |

`package.json`: drop the `@effect/graphql-generator` dep and `generate` script; keep the rest.

## Capabilities

Differ from Linear — Jira issues have no reactions and Jira has no composer-holdable templates:

```ts
const CAPABILITIES: IssueCapabilities = {
  create: true,
  edit: true,
  comment: true,
  labels: true,
  assignees: true,
  linkedPullRequests: true,
  events: true,
  search: true,
  reactions: false,
  templates: false,
};
```

## Method → REST v3 mapping

```
probeCredential   GET  /rest/api/3/myself  +  GET /rest/api/3/project/search   (account + scopes)
getViewer         GET  /rest/api/3/myself                                       (accountId)
listIssues        POST /rest/api/3/search/jql        (build JQL from scope/state/labels/assignee/text)
getIssue          GET  /rest/api/3/issue/{key}?expand=renderedFields,changelog  + /comment
getComments       GET  /rest/api/3/issue/{key}/comment?startAt=…
create            POST /rest/api/3/issue
comment           POST /rest/api/3/issue/{key}/comment
update            PUT  /rest/api/3/issue/{key}
setState          GET  /rest/api/3/issue/{key}/transitions  then POST (Jira moves by transition)
listCandidates    GET  /rest/api/3/label  +  GET /rest/api/3/user/assignable/search
listTemplates     — (capabilities.templates:false)
setReaction       — (capabilities.reactions:false)
```

## Concept mapping

- **scope** = Jira **project key** (`ENG`); `scopeNoun: "project"`.
- **issue key** = `ENG-123`; Linear's `parseIdentifier` regex works unchanged.
- **state**: map Jira `statusCategory` (`new` / `indeterminate` / `done`) → contract open/closed,
  the way Linear maps workflow-state `type`. Closed close-reason from the category.
- **events**: from the `changelog` expand, mapped like Linear's `toEvents`.
- **linked PRs**: Jira dev-status / remote links → `IssueLinkedPullRequest` (GitHub/GitLab URL regex
  reusable from Linear's `toLinkedPullRequests`).

## Real wrinkles (where the time goes)

1. **ADF, not markdown — biggest cost.** Jira v3 reads/writes bodies as Atlassian Document Format
   (JSON), where Linear got markdown for free. First cut: **read** via `renderedFields` (HTML) →
   markdown, **write** by wrapping markdown lines in a minimal ADF paragraph document. A faithful
   markdown↔ADF converter is a follow-up. **Spike this first to de-risk.**
2. **JQL assembly** replaces Linear's structured filter — careful string-building, escape the
   free-text `query` against JQL injection.
3. **Transitions, not status ids** — `setState` resolves the target state name against the issue's
   available transitions and fails cleanly when the workflow has no path there.
4. **Pagination** — `startAt`/`maxResults` (and `nextPageToken` on `/search/jql`) mapped to the
   contract's opaque `cursor`.

## Test plan

Mirror `LinearIssueTracker.test.ts`: recorded JSON fixtures per endpoint, assert each method maps
to the contract shape. Must cover: JQL built for each state/involvement/label/assignee combo;
transition resolution incl. the no-path failure; ADF read (rendered HTML → md) and write (md → ADF)
round-trip for a representative body; `probeCredential` rejecting each malformed packed-credential.

## Order of work

1. Spike ADF read/write converter against a real issue body (riskiest unknown).
2. `JiraApi.ts` — client, Basic auth from packed credential, the endpoints above.
3. `JiraIssueTracker.ts` — the 10-method adapter.
4. `driver.ts` + register in `IssueTrackerRegistry.ts`.
5. Tests. Then `vp run check:changed`.

## Out of scope (follow-ups)

- Desktop issue-tracker connect + issues UI (Go client has none; mobile is already generic).
- Jira Server / Data Center (v2, wiki markup, PAT bearer).
- OAuth 3LO; real `baseUrl`/`email` connect fields; faithful markdown↔ADF converter.
