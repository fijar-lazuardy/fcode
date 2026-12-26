# 12 — Teams on the phone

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

## Stages (2026-12-25)

The phone app is revamped in place in `apps/mobile` into a pure fcode client, then gets teams. Each
stage ends in a commit with its checks passing.

| Stage | Work                                                                                         | State              |
| ----- | -------------------------------------------------------------------------------------------- | ------------------ |
| 1     | Untangle pairing from T3 Connect                                                             | done               |
| 2     | Remove sign-in, T3 Connect and push                                                          | done               |
| 3     | Remove trackers, OTA updates and Diagnostics; legal pages; release check                     | done               |
| 4     | fcode names, app ids and links                                                               | done               |
| 5     | Icons                                                                                        | done               |
| 6     | Teams groundwork                                                                             | done               |
| 7     | Team picker                                                                                  | done               |
| 8     | Brief card                                                                                   | done               |
| 9     | Steps, verdicts and child rows                                                               | done               |
| 10    | Teams settings                                                                               | done               |
| 11    | Notifications from the own server through Firebase Cloud Messaging (Android; off by default) | built (2026-12-26) |

Stage 11 (2026-12-26): the user chose Firebase instead of the planned direct connection, which would
have kept an Android background service alive. The server sends data-only messages with a service
account key from the user's own project (`fcode notifications set-key`), the app is built with that
project's `google-services.json`, and nothing else of Firebase is added. Setup is in
[mobile notifications](../docs/user/mobile-notifications.md). Delivery was checked with a real
Firebase project on an Android 16 emulator, not yet on a phone.

Notification details (2026-12-26): a notification names the thread and project and shows the command
or question, and an approval can be allowed once or declined from it. The title, project, text and
one-use answer tokens travel sealed with AES-256-GCM under a key the phone made and registered with
its own server, so Google reads only the kind, the server and thread ids, a hash as the alert id and
the time. Android only. A press is sent once, straight to the server's HTTP address, with no later
retry. Covered by tests; checked on an Android 16 emulator, not yet on a phone.

Thread links (2026-12-26): a copied link is `fcode://threads/<environment>/<thread>`. Links to
T3's web app are ordinary web links now, and nothing in the product points there.

## Names still spelled t3

The app is `dev.fcode.mobile` with `fcode` schemes. These keep the old spelling on purpose:

| Name                                                                                                                    | Why                                                                     |
| ----------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| `/.well-known/t3/environment`, `urn:t3:*`, `x-t3-*`, `t3_session`, `t3-*` JWT types                                     | Server protocol. Renaming breaks paired devices and the desktop         |
| `t3-thread://` and similar links, the `t3-code` MCP server name, `t3.json`                                              | Written into threads and projects that already exist                    |
| `t3-theme`, `t3-color-scheme` and other names inside rendered HTML frames                                               | Contract between server HTML and every client                           |
| `t3code` app links (`t3code://pair`, thread and prompt links)                                                           | Read only, for links printed or copied before the rename. Never emitted |
| `https://t3.codes/schema/t3.json`, the `app.t3.context-fragment` clipboard type                                         | Repositories reference the schema; the type is not a link               |
| "T3 Code" in agent instructions, MCP tool text, CLI output, policy templates and provider client names                  | Not shown by a client, or read by another system                        |
| `T3 Code · …` labels of links made before the rename                                                                    | Stored sessions                                                         |
| Storage keys and cache folders                                                                                          | Renaming loses saved data                                               |
| `T3CODE_*` variables, `@t3tools/*` packages, `t3-*` native module names and their `T3…` classes, `com.t3tools.*` groups | Build names that no user sees                                           |

## Notes for the teams stages

- Wire types come from `packages/contracts`, so there is no second schema to keep in step, unlike the
  desktop app. Shared logic (summary text, role names, who is read-only, team patches) goes in
  `packages/client-runtime`.
- Team picker: `new-task-flow-provider.tsx` builds the launch. Send the team shown, or an explicit
  null for none. Picking a team sets the model to its lead. For an existing thread,
  `thread.metadata.update` carries it.
- Brief card: reuse `ProposedPlanCard.tsx`. Hide the ordinary question that backs it, or it is asked
  twice.
- Teams settings: `SettingsServerControlsRouteScreen.tsx` and the project filter already handle server
  settings and project overrides. A team is replaced whole, so send unknown fields back.
- Copy needs every language in `src/i18n/translations` (`vp run i18n:check`).
- A server without teams must hide all of it. Detect teams through a new environment capability,
  `agentTeams`.

## Out of scope

Removing iOS from the app. iPhone: this plan is Android only, because installing our own build on iOS
needs a Mac and an Apple developer account.
