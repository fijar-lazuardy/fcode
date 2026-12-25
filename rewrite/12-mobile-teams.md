# 12 — Teams on the phone

> On hold since 2026-12-25. The phone app is to be revamped first, perhaps in its own folder and with
> parts left out. Plan that before any stage below.

Status: **planned (2026-12-25)**. Follows [11-agent-teams.md](11-agent-teams.md). Goal: start and steer
team work from an Android phone, with the desktop off.

## What the phone can do without any of this

The T3 Code Android app should still work with this server as a remote client: `fcode pair`, then scan
the code. **Not checked since the rename**, so M0 comes first.

- The server gives a new thread its project's default team. A thread started on the phone uses that team.
- The app already shows child threads, approvals and questions.
- Plan approval (5a) is also asked as an ordinary question in the thread, so an app that knows nothing
  about teams can still answer it. This is a requirement on 5a, not a nicety.

What is missing: seeing or choosing the team, a proper brief card, and editing teams.

The server PC must be on and reachable over Tailscale. Agents never run on the phone.

## Stages

Each ends in a commit with its checks passing.

| Stage | Work                                                          | Needs | State |
| ----- | ------------------------------------------------------------- | ----- | ----- |
| M0    | Pair the installed app and run one thread with a default team | 3a    |       |
| M1    | Build and install this repo's Android app on the phone        |       |       |
| M2    | Team in the new-task composer and in a thread's settings      | 3b    |       |
| M3    | Child rows show role and model; read-only children say so     | 6b    |       |
| M4    | Brief card: goal, "done when", plan, approve, ask for changes | 5b    |       |
| M5    | Steps in Fixed flow, review verdicts, skip a step             | 6b    |       |
| M6    | Settings → Teams: list, editor, default, project choice       | 3b    |       |

M2 and M4 matter most for working away from the desk. M6 is last: teams change rarely, and the desktop
can edit them.

### M0 — check the installed app

You do this one: on the server run `fcode pair`, scan the code in the app, start a thread in a project
whose default team is set, and confirm that children appear. If pairing or the thread fails, that is
fixed before anything else here.

### M1 — a build of our own

The store app cannot show our changes. This PC has no JDK, Android SDK or `adb`. Choose one:

- **Build here** (recommended): install JDK, SDK and `adb`, then
  `T3_NATIVE_CLIENT_BUILD=local vp run mobile:install android`. Free, and repeatable offline.
- **EAS cloud build**: nothing to install, but needs an Expo account of ours and sends the source there.

Use the `preview` variant. It installs beside the store app, so nothing is lost if it fails. Push
notifications come from T3's own service and will probably not work in our build; check this early,
because knowing that a plan waits for you is most of the point on a phone.

### M2 to M6 — notes

- Wire types come from `packages/contracts`, so there is no second schema to keep in step, unlike the
  desktop app. Shared logic (summary text, role names, who is read-only, team patches) goes in
  `packages/client-runtime`.
- M2: `new-task-flow-provider.tsx` builds the launch. Send `agentTeamId` only when the user picked one;
  leaving it out means the project's default. Picking a team sets the model to its lead. For an existing
  thread, `thread.metadata.update` carries it.
- M4: reuse `ProposedPlanCard.tsx`. Hide the ordinary question that backs it, or it is asked twice.
- M6: `SettingsServerControlsRouteScreen.tsx` and the project filter already handle server settings and
  project overrides. A team is replaced whole, so send unknown fields back.
- Copy needs every language in `src/i18n/translations` (`vp run i18n:check`).
- A server without teams must hide all of it: `agentTeams` is absent from its settings.

## Out of scope

Removing Clerk, T3 Connect and iOS from the app, and renaming it. That is the wider mobile plan in the
roadmap. iPhone: this plan is Android only, because installing our own build on iOS needs a Mac and an
Apple developer account.
