# FCode — Desktop Plan (Phase 2: Go + MyGo native client)

> When approved, save as `rewrite/02-desktop-plan.md`. The server plan is already `rewrite/01-server-plan.md`.

## Context

The Electron desktop uses about 250 MB of RAM and is deleted in server-plan Chunk 5. The replacement is a pure-Go desktop app on **MyGo native UI**: GPU-drawn, no webview, no cgo, needs only GTK 3 at runtime on Linux, MIT-licensed, Go 1.27+. It connects to the `fc` server over Tailscale the same way the Android app does. Targets: macOS and Linux, under 50 MB RSS.

How it's used: the client never runs agents. Projects, provider CLIs and threads all live on the **server** PC. The client browses the server's disk, adds projects there and drives turns remotely. It connects to `http://<server-tailscale-ip>:<port>` (server plan Chunk 4b), with the address taken from the `fc pair` link.

Decisions I made as defaults (say if you want them changed):

- **Location**: `desktop/` at the repo root. A standalone `go.mod` matches the Phase 3 layout and keeps it outside the pnpm `apps/*` workspace.
- **Auth v1**: Bearer token, with no DPoP. The 30-day session doesn't renew and Tailscale handles network trust. The token is stored in a 0600 JSON file under `App.Path(mygo.PathUserData)`. DPoP is an optional later chunk.
- **Protocol types**: hand-written Go structs for the small subset in use, with no codegen. There is no OpenAPI or JSON Schema to generate from, and `rpc.ts` has 259 RPCs while we need about 6.
- **WebSocket library**: `github.com/coder/websocket`. MyGo's websocket plugin only works inside webview pages.
- **Scope addition**: approvals and interrupt are **P0**. The analysis doc left them out, but without them any turn that needs an approval hangs.

## Protocol summary (what the client must implement)

The `t3` in wire strings (`/.well-known/t3/environment`, `urn:t3:…`) is kept on purpose for now; see server plan Chunk 1b.

- **Pairing**:
  1. Parse the link (port `packages/shared/src/remote.ts:205`: `token` in the hash or query, optional `host`, or a manual host plus 12-character code).
  2. `GET /.well-known/t3/environment`: needs `orchestrationProtocolVersion == 2`. Check this _before_ redeeming, so a wrong server doesn't use up the token.
  3. `POST /oauth/token`, form-encoded: `grant_type=urn:ietf:params:oauth:grant-type:token-exchange`, `subject_token=<code>`, `subject_token_type=urn:t3:params:oauth:token-type:environment-bootstrap`, `requested_token_type=urn:ietf:params:oauth:token-type:access_token`, `client_label`, `client_device_type`, `client_os`.
- **Connect**:
  1. `POST /api/auth/websocket-ticket/rpc`, falling back to the bare path on 404, with `Authorization: Bearer`. Returns `{ticket, expiresAt}`.
  2. `GET /ws?wsTicket=…&orchestrationProtocol=2&frameParts=1`. An HTTP 426 means a server version mismatch.
- **Framing**: Effect RPC JSON. Each text frame holds one message or an array of them.
  - Client sends: `Request{id,tag,payload,headers}`, `Ack{requestId}`, `Interrupt`, `Ping`.
  - Server sends: `Chunk{requestId,values}`, `Exit{Success|Failure(cause)}`, `Defect`, `ClientProtocolError`, `Pong`.
  - Ack every chunk; the server allows only 8 unacked chunks per stream.
  - Ping every 5s. Drop the socket after 15s with no frames.
  - Frame parts: every part except the last starts with `\u001e`. Strip the prefix and concatenate (`packages/shared/src/socketFrameParts.ts`).
- **RPCs** (`packages/contracts/src/rpc.ts`, `orchestrationV2.ts`):

  | RPC                                                                                                                                  | Use                                                                                                                                                                                                   |
  | ------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
  | `subscribeServerConfig`                                                                                                              | Session is ready on its first snapshot; also lists providers and models                                                                                                                               |
  | `orchestration.subscribeShell`                                                                                                       | Projects and threads: a snapshot, then `synchronized`, then sequenced deltas                                                                                                                          |
  | `orchestration.subscribeThread`                                                                                                      | A projection snapshot followed by `{kind:"event",sequence,event}`                                                                                                                                     |
  | `orchestration.launchThread`                                                                                                         | New thread. Needs `workspaceStrategy` (default `{type:"root"}`, which works in the project folder on the server), `modelSelection`, `runtimeMode` and `interactionMode`; `initialMessage` is optional |
  | `filesystem.browse` `{partialPath, cwd?}`                                                                                            | Autocomplete server directories (accepts `~`)                                                                                                                                                         |
  | `projects.mutate` with `project.create`                                                                                              | Add a project: `projectId` (a client uuid), `title` (the path's basename), `workspaceRoot` (an absolute server path)                                                                                  |
  | `orchestration.dispatchCommand` with `message.dispatch` / `run.interrupt` / `runtime-request.respond` / `thread.model-selection.set` | Mutations                                                                                                                                                                                             |
  | History `GET /api/orchestration/threads/:id/history`                                                                                 | Older messages, loaded lazily                                                                                                                                                                         |

  Leave the `acceptCompact*` / `acceptDedupedBodies` flags **off** so payloads stay plain.

## Chunk 0: MyGo spike, a go/no-go gate (2 days)

Build `desktop/spike/` with `mygo init -template native`:

- a `ui.Sidebar`, `ui.Split` and `ui.List` showing 2,000 messages with `FollowEnd`;
- a goroutine streaming fake tokens into `markdown.Stream` through `win.Update`;
- a `ui.TextArea` that sends on Enter (`OnTextKey` with `KeyEnter`, `Mods==0`).

Run it on Linux (X11 and Wayland) and on macOS. Measure RSS while idle and while streaming (`ps -o rss`, or `smem` for PSS on Linux; `footprint` on macOS).

**Gate**: idle under 50 MB, streaming smooth, no blank-window or GTK problems. **If it fails**, stop and decide whether to use MyGo web windows instead or a different toolkit. Don't push through.

## Chunk 1: RPC transport `desktop/internal/rpc` (2 days)

- Connect, the JSON envelope types, request-ID allocation and dispatching messages to waiting requests.
- `Stream(tag, payload) (<-chan json.RawMessage, cancel)`: acks each chunk after it is delivered and sends `Interrupt` on cancel. `Call` handles single-response requests.
- Ping/pong watchdog, frame-part reassembly, decoding of `Exit`/`Failure` causes into Go errors.
- Tests: an in-process fake server (`httptest` plus websocket). Use fixture shapes from `apps/server/src/ws.test.ts:1182` and `orchestration-v2/ThreadTransportPerformance.test.ts:32`. The tests should prove intent:
  - a stream stalls without acks;
  - split frames reassemble byte-for-byte;
  - the watchdog fires at 15s (use a fake clock, no sleeps).

## Chunk 2: Pairing and auth `desktop/internal/auth` (1½ days)

- Link parser (a port of `remote.ts:205`, with its test cases ported too), the well-known check, the token exchange, ticket minting with the 404 fallback, and the credential store (0600 file, one entry per environment).
- Integration test: `go test -tags integration`, which needs `FCODE_TEST_SERVER` and `FCODE_TEST_PAIRING_URL` from an isolated server (server plan Chunk 0). The test is **reported as skipped** when they are unset, not silently passed.

## Chunk 3: Session supervisor `desktop/internal/session` (2 days)

Port the rules from `docs/internals/09_connection-runtime.md`:

- one supervisor per environment, with jittered capped backoff that resets only after a stable connection;
- a fresh ticket for every connect;
- "ready" only after the first `subscribeServerConfig` snapshot;
- durable subscriptions re-issue with `afterSequence` on reconnect; `snapshot-required` means reload the snapshot;
- an auth failure (401) parks the supervisor and shows "re-pair", with no retry loop;
- mutations are never replayed, and each uses a fresh `commandId`.

Exposes a state enum (connecting / ready / offline / auth-required / version-mismatch) for the UI.

## Chunk 4: State and projection `desktop/internal/state` (3 days, highest risk)

1. Read `packages/client-runtime/src/state/{shell,threads,orchestrationV2Projection}.ts` and the event union in `orchestrationV2.ts`. List the event types and pick the subset that changes what we render: messages and their streaming deltas, turn items (summary only), run status, runtime requests.
2. Go types for the shell snapshot and deltas and for the thread projection subset. Decoding tolerates unknown fields and unions.
3. The reducer applies the chosen events. Unknown event types advance the cursor (matching `orchestrationV2.ts:4408`). A relevant event we can't apply triggers a re-snapshot (resubscribe without `afterSequence`). That's simpler than porting the whole reducer.
4. **Golden test (the key intent check)**:
   - record the real frames of a `Replay (dev)` turn into `testdata/`;
   - apply snapshot plus events through the reducer;
   - check that the result equals a fresh snapshot taken after the turn.
     If the server's event semantics drift, this test breaks.

## Chunk 5: Core UI `desktop/ui` (4 days)

- **Pairing screen**: paste a link or enter host plus code. Errors to show: wrong server, expired code, version mismatch.
- **Sidebar**: projects, each with its threads (from the shell), sorted by activity, plus a "new thread" button.
- **Add project**:
  - a path field for the server's filesystem, autocompleted with `filesystem.browse` starting from `~`;
  - it sends `projects.mutate` with `project.create` and `createWorkspaceRootIfMissing: false`, so a typo shows an error instead of creating a folder;
  - it refuses a path that already belongs to a project, checking the shell first as `apps/mobile/src/features/projects/AddProjectScreen.tsx:853` does;
  - once the new project appears in the shell stream, it selects it.
- **Thread view**: `ui.List` with `FollowEnd`. User and agent messages render with `markdown.Stream` while streaming and `markdown.View` once settled. Turn items show as collapsed one-line rows. Older history loads when you reach the top (history route).
- **Composer**: `TextArea` with `Lines(1,8)`. Enter sends `message.dispatch` (`start_immediately`, or `queue_after_active` while a run is active). Shift+Enter inserts a newline. In a new thread, the first send is `orchestration.launchThread` with `initialMessage` and `workspaceStrategy: {type:"root"}`.
- **Connection banner**: driven by the supervisor's state.
- Every background update goes through `win.Update`; UI code never touches the network.

## Chunk 6: Turn control (2 days)

- Stop button: sends `run.interrupt` for the active run.
- Approval cards from `runtimeRequests`: accept, accept for session, decline. Each sends `runtime-request.respond`, and the card clears when the matching event arrives (the server stays authoritative).
- Model picker from `config.providers` → `thread.model-selection.set`.

## Chunk 7: Settings and polish (2 days)

- Environment list: add, remove, re-pair.
- A new-thread option to run in a server-side worktree (`workspaceStrategy: {type:"worktree", baseRef}`) instead of the project folder.
- Paired devices: list them with `subscribeAuthAccess` and revoke with `POST /api/auth/clients/revoke`, so you can cut off a lost laptop from any client.
- Theme: light, dark, system.
- Shortcuts: new thread, focus composer, stop run, next/previous thread.
- Optional notification when a turn completes or needs approval (P3).
- Optional DPoP chunk if you want token binding: an ES256 P-256 proof (header `jwk`; payload `htm`/`htu`/`jti`/`iat`/`ath`; raw r‖s signature), 1-hour tokens renewed 60s before expiry, and `&dpop=` on `/ws`.

## Chunk 8: Package and measure (1 day)

- `go tool mygo build -platform linux/amd64,darwin/universal`.
- A RAM script that records idle, one long thread and streaming, against the 50 MB target.
- `desktop/README.md`: install GTK 3, build, pair over Tailscale.

**Total**: about 3–3½ weeks, close to the analysis doc's estimate.

## Out of scope for v1

Terminal and command-output streams (`subscribeCommandOutput`), diffs and file previews, attachments, speech, guest links, peer environments, Windows, auto-update.

## Verification (each chunk)

- `cd desktop && go vet ./... && go test ./...`. The integration tests run against an isolated server (`--base-dir <scratch>`, never `~/.t3/userdata`), paired with `node apps/server/src/bin.ts pair`.
- End to end, after Chunk 6:
  1. pair over the Tailscale URL from the laptop and the gaming PC, and keep both connected at once;
  2. add a project by browsing the server's disk;
  3. start a Replay turn, then a real `claude` turn, and watch them stream on both clients;
  4. approve a request;
  5. interrupt a turn;
  6. run `systemctl --user restart fc` on the server, and check both clients reconnect and resume with no duplicated messages;
  7. check the RAM numbers.
