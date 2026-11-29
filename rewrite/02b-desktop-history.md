# fcode desktop: thread history

Desktop plan: `02-desktop-plan.md`. Comes before the visual polish in `02c-desktop-polish.md`.

## The bug

Threads created in the desktop client vanish from the sidebar after the app restarts. Projects come
back; every project shows only "New thread".

**Confirmed a desktop-client bug:** the T3 Code desktop app, connected to the same fcode server, lists
every one of these threads (plus a "Settled" section). The data is on the server
(`statev2.sqlite` under its `--base-dir`); the Go client stores only credentials and settings.

**Likely cause:** threads created during a session arrive as live shell deltas, which the client
handles. On startup the client rebuilds from the shell **snapshot**
(`orchestration.subscribeShell`, `internal/state/shell.go`). It reads the projects correctly but ends
up with no threads. Either the snapshot carries threads under another field or shape than
`shellItem.Snapshot.Threads`, or the server sends only some threads in it (recent or active, as T3's
"Settled" section suggests) and the rest through another call.

## Fixed (2026-11-29)

Cause: `subscribeShell` sends the full snapshot (all threads), then an _enrichment_ snapshot
carrying `resolvedRepositoryIdentityRoots` with `threads: []`, meant only to refresh project
repository identities (`mergeShellSnapshotProjects` in `shellReducer.ts`). `Shell.Apply` replaced
the threads with it. It now ignores an enrichment snapshot once a snapshot is held
(`TestEnrichmentSnapshotKeepsThreads`). The server doesn't split settled threads in the snapshot
(the client doesn't send `omitOlderSettled`), so step 3 is optional polish, not part of the fix.

## Original steps

1. **Capture what the server sends.** Against the real server (or a copy of its
   `statev2.sqlite` served from a scratch `--base-dir`, never the live one), log the raw first
   `subscribeShell` item. Compare it with `packages/client-runtime/src/state/shellReducer.ts`
   (`applyShellStreamEvents`) and the shell snapshot schema in `packages/contracts`.
2. **Fix `state.Shell`** so the snapshot fills `Threads`: the right field and shape, plus any
   archived/settled split or paging the server uses. If threads come through a separate RPC, fetch
   them after the snapshot in `internal/app/env.go`.
3. **Sidebar:** if the server separates settled threads, show them under a collapsible
   "Settled" section, as T3 does.
4. **Test:** a recorded snapshot in `internal/state/testdata` that holds threads. Add an app test
   that restarts the harness and expects them in the sidebar. While the server is up, also record the
   golden thread stream the skipped `TestReplayedStreamMatchesFreshSnapshot` needs (see the
   `-tags record` command in the progress notes).
5. **Check by hand:** create a thread, quit, reopen, open the thread, and its messages are there.
