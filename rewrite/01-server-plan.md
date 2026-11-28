# FCode — Server Plan (Phase 1: Strip & Clean, server first)

## Context

`FORK_EFFORT_ANALYSIS.md` sets the goal: a private, minimal fork of T3 Code, renamed **`fc`**, in which the `fc` server runs over Tailscale with no telemetry, no Clerk and no T3 Connect, and no longer hosts the web UI. This plan breaks the **server** part of Phase 1 into chunks you can check one at a time. Desktop (Go) and mobile get their own plans later.

Target setup: one **server** PC runs `fc` permanently as a systemd user service, with the provider CLIs (`claude`, `codex`) installed and logged in there. Projects live on the server's disk. **Clients** (laptop, gaming PC, Android) connect over Tailscale, and every agent runs on the server. For the build order across plans, see `00-roadmap.md`.

Decisions (confirmed):

- **Pairing**: keep the existing one-time token, URL and QR flow (plain `fc pair`: it reads the host the server is bound to, so with `--host <tailscale-ip>` it prints `http://<tailscale-ip>:<port>`, as `t3` does today). No Tailscale Serve or MagicDNS, because your tailnet uses its own DNS. There is no PIN, and no new auth code gets written.
- **Depth**: first switch off everything that sends data out, then delete code one area at a time in separate chunks.
- **Features**: remove opt-in agent feedback (it goes through PostHog) and guest share links (they need Connect).

What exploration found, and what changes in the analysis doc:

- Only two things send data out by default: `AnalyticsService` (PostHog at `ingest.t3.codes`, with a hardcoded key) and relay tracing. **Self-update is a third risk**: `cloud/selfUpdate.ts`, `cloud/npmRelease.ts` and `cli/install.ts` pull the _upstream_ `t3` npm package and the `t3.codes/install.sh` script, which would overwrite the fork.
- `observability/`, `resourceTelemetry/`, `diagnostics/` and `milestones/` stay on the machine and run real features. **Keep them.** (The analysis doc's "delete telemetry/" is narrower than it sounds.)
- Connect is already off unless `T3CODE_RELAY_URL` and the `T3CODE_CLERK_*` keys are set (`cloud/publicConfig.ts:221 hasCloudPublicConfig`).
- `cloud/` is mixed. `t3 service install` / `t3 up` (`bootService.ts`, `pinnedRuntime.ts`, `serviceLauncherClient.ts`…) writes a systemd user unit, but its `ExecStart` runs a pinned runtime **downloaded from upstream GitHub releases**, and a fork has none. Chunk 4b replaces it with a plain unit file.
- At startup, `fixPath` (`server.ts:991`, `os-jank.ts`) runs `$SHELL -ilc` to get `PATH`. That means `claude` and `codex` installed in `~/.local/bin` or through fnm resolve even under systemd. Fallback: absolute `binaryPath`s in settings.
- A headless start never creates a project from its working directory. Clients add projects with `projects.mutate` (`project.create`) and `filesystem.browse`. Several clients can be paired at once, each with its own 30-day session.
- The Electron `apps/desktop` loads `apps/server/dist/client`, the copied web build. Deleting web therefore breaks it, so it is removed in the same chunk (it is being rewritten in Go anyway).

Ground rules for every chunk: one commit per chunk, on a `fcode/server-strip` branch. Use an isolated state directory only, never `~/.t3/userdata`. Don't run repo-wide checks.

---

## Chunk 0: Baseline (½ day)

1. `fnm use 26`, add `.node-version` containing `26` (root `engines.node` is `26.13.1`), then `vp i`.
2. Start the server in isolation: `cd apps/server && T3CODE_NO_BROWSER=1 node scripts/dev.ts --base-dir <scratch>/fc-iso --port 13780 --mode web`.
3. Run `node apps/server/src/bin.ts pair` and pair the Android app (`test-t3-mobile`). Run one turn with the `Replay (dev)` provider.
4. Record a **network baseline**: `strace -f -e trace=connect -o <scratch>/net.log <server cmd>` during the turn, then list every non-loopback destination.
5. Record baseline results for `ws.test.ts`, `http.test.ts`, `serverRuntimeStartup.test.ts`, `bootstrap.test.ts` and `cli/config.test.ts` (`vp test run apps/server/src/<file>`).

**Done when** the baseline works end to end and the outbound destinations are written down.

## Chunk 1: Stop all outbound reporting (1 day)

- `telemetry/AnalyticsService.ts`: add `layerNoop` (`record → Effect.succeed(false)`, `flush → Effect.void`, `recordOwners → Effect.void`). Swap it in at `server.ts:876`. Remove the hardcoded PostHog key and host defaults.
- Connect: make `hasCloudPublicConfig` always return `false`, and strip the build-time relay and Clerk defines from the server build config. `binCli.ts` already swaps in the "Connect unavailable" `connect` command in that case.
- Relay tracing: make `isRelayTracingEnabled` (`packages/shared/src/otelEnvironment.ts`) return false and drop the baked-in fallback at `cloud/publicConfig.ts:86`.
- Self-update: replace `ServerSelfUpdate` and the npm-release service (`server.ts:968`, injected at `ws.ts:1586`) with stub layers that report "updates not supported". That way `server.updateServer` and `server.getNpmRelease` still answer. Disable `cli/update.ts`/`cli/install.ts`. The server then never contacts npm, GitHub releases or `t3.codes` for updates.
- Test: one test that asserts the server's production layer contains no analytics or update path that makes HTTP calls. It should fail if someone wires the real layer back in.

**Done when:**

- typecheck passes;
- the baseline tests show the same results as in Chunk 0;
- an strace run shows only loopback, Tailscale and provider API destinations;
- `grep -r "ingest.t3.codes\|phc_" apps/server/dist` finds nothing after `vp run build:bundle`.

## Chunk 1b: Rename the server to `fc` (½ day)

This is a separate chunk so it can be done before any big deletions, and so `fc` can never touch a real T3 Code install.

- `apps/server/package.json`: change `name` from `t3` to `fc`, and `bin` from `t3` to `fc` (`./dist/bin.mjs`). Rename the CLI program name and help text in `binCli.ts`.
- Change the default state directory from `~/.t3` to `~/.fc` (find the default in `apps/server/src/config.ts` / `cli/config.ts`). Change the default port from 13773 to something else, so `fc` and T3 Code can run side by side.
- **Keep for now:**
  - the `T3CODE_*` env var names and the `@t3tools/*` package scopes, which go away in the separate-repo rewrite;
  - the wire strings `/.well-known/t3/environment` and `urn:t3:…` token types. Renaming them would break the current Android app until the mobile plan.

**Done when:**

- `fc --help` and `fc pair` work, and the help text no longer says `t3`;
- with `HOME=<scratch>/home` and no `--base-dir`, a fresh start creates `<scratch>/home/.fc` and no `.t3`;
- typecheck passes and the baseline tests are green.

**As done (2026-11-28, done last):** commit a912caf790.

- The command is `fcode`, not `fc` (user's call): `fc` is a bash/zsh/sh builtin, so `fc pair` in a shell runs history editing instead. The product name stays `fc`, along with `~/.fc` and the `fc` systemd unit. The README links `dist/bin.mjs` to `~/.local/bin/fcode`.
- The workspace package stays `t3` (user's call), so `vp run --filter t3 …`, the CI owners and the release tooling are unchanged.
- Default home `~/.fc` (`resolveBaseDir`, plus the sudo case in `cli/browser.ts`), default port 3780 (the dev-runner base stays 13773). CLI hints (`resolveHostCliCommand`) say `fcode …` and look for `fcode` on PATH; the npx/pnpm package spec stays `t3`.
- The help text says fc/fcode throughout, except the `auth connect-device` and `auth session revoke` text about T3 Connect (that feature's leftovers). The `pair` notes now say to bind `--host` to the Tailscale IP, instead of `t3 up` / `--tailscale` (Serve) / T3 Connect.
- Kept as data: checkpoint commit messages, session labels (`t3 pair`, `t3 cli`, `t3 feedback cli`) and the feedback subject literals.
- Verified: `fcode --help` from zsh and bash; with a scratch HOME and no `--base-dir`, `serve` creates `.fc` and no `.t3`, and `pair` finds it.
- Cleanup after 1b: commit 76f1ca0fa1. dev-runner and migrate-dev-db now treat `~/.fc` as the live home. Dev pairing and startup URLs ignore the placeholder devUrl (it only marks dev state). `auth connect-device` is gone, along with its CLI-only helpers. The banner and browser messages say fc. `dev:share` is removed. `cliCompileCache.test.ts` now checks `__process-launcher`.
- Renamed to fcode everywhere afterwards (user's call): commit 72a47ca984. The state dir is `~/.fcode`, the unit is `fcode.service` and the checkout lives at `~/fcode`. Where this plan says `fc`, `~/.fc` or `fc.service`, read the fcode names.
- Still T3-named: the T3 Connect wording in `auth session revoke`, the Codex ChatGPT return URL `/welcome` (a web page fc doesn't have), and mobile's Connect approval UI (mobile plan). `ServerBrowser.test.ts` needs a local `npx playwright install`.

## Chunk 2: Delete analytics code (1 day)

- Remove the ~15 `.record(` call sites (in `ws.ts`, `serverRuntimeStartup.ts`, `mcp/McpHttpServer.ts`, `provider/CodexChatGptAuth.ts`, `orchestration-v2/{ProviderEventIngestor,ProviderTurnStartService,RunExecutionService}.ts` and others).
- Delete `AnalyticsService`, `Identify.ts`, `ProviderUsageAnalytics.ts` and `DelegatedTaskAnalytics.ts`. Delete `FeatureUsage.ts` and `ProviderDimensions.ts` only if nothing else uses them. Remove `layerNoop` and its wiring.
- Remove the `T3CODE_POSTHOG_*` env reads. Update the test stubs (`guest/*.test.ts`, `CodexChatGptAuth.test.ts`, `mcp/toolkits/core.test.ts`, `feedback/*.test.ts` …).
- **Agent feedback stays, local only** (decided 2026-11-28). `FeedbackStore.deliver` sends through `analytics.record`. Make it store-only instead: the report is kept in `agent_feedback` with `sent = 0`, and nothing is sent. Keep the MCP tool, the CLI command and the agent instructions unchanged, so no evals are needed.
- **Moved out of this chunk:** `packages/shared/src/telemetryId.ts` goes in Chunk 5 (web/desktop use it) or the mobile plan (`client-runtime/authorization/remote.ts` uses it). `T3CODE_TELEMETRY_ENABLED` in `shared/otelEnvironment.ts` and `contracts/resourceTelemetry.ts` gates relay tracing, so it goes in Chunk 4.

**Done when** `grep -ri "analytics\|posthog" apps/server/src` only finds code that is unrelated, typecheck passes, the baseline tests and `feedback/*.test.ts` are green, and filing feedback through the MCP tool still stores it locally.

## Chunk 3: Feedback and guest links: no code change

Decided 2026-11-28, so Chunk 2 runs right after Chunk 1.

- Agent feedback is kept as local storage (see Chunk 2).
- Guest links are kept but unused. fc is for personal use, and guest links only show a thread to someone who isn't paired. Removing them would touch the orchestration event schemas (`contracts/orchestrationV2.ts`, `GuestShareDecider`, `ProjectionStore`), which persisted thread history and client sync depend on, plus about 15 Android files. Over Tailscale, only tailnet devices can open a guest link anyway.

## Chunk 4: Remove Connect, relay and Clerk (2 days, the riskiest chunk)

- Delete `relay/` (`AgentAwarenessRelay`, `HeldHooksWaker`, `relayEnvironmentClient`).
- Delete the Connect-only files in `cloud/`:
  - `CloudLink`, `CliTokenManager`, `cliAuthHtml`, `CliState`, `publicConfig`, `config`
  - `ManagedEndpointRuntime`, `managedTunnelStartup`, `RelayClientLedger`, `ConnectReachability`
  - `http.ts`, `relayTracing`, `traceRelayRequest`, `relayResponse`, `linkChecks`
- `server.ts`: remove these layers:
  - `layerRelayClient` (~348), `layerCloudManagedEndpointRuntime` (594)
  - the relay part of `layerScheduledTaskWebhookOrigin` (610): webhooks should use the direct or Tailscale endpoint
  - `AgentAwarenessRelay`/`HeldHooksWaker` (734), `CloudHttp`/`RelayDeliveryProof` routes
  - `layerCloudDesiredLinkReconcile` (1181), the `cloudLinkParked` wait (1395)
  - `CloudLink`/`ConnectReachability` (1422), `RelayTracing` (1431)
- `auth/EnvironmentAuth.ts`: remove `CLOUD_CONNECT_SUBJECT`, `issueConnectCredential`, the connect-device approve/list/revoke methods and the cloud JWT errors. Drop the `cloud/` imports from `auth/http.ts`, `McpOAuth.ts`, `mcpOAuthHttp.ts` and `replayMarkers.ts`. **Leave local pairing untouched**: `PairingGrantStore`, `SessionStore`, `dpop`, `/oauth/token` and the WebSocket ticket.
- CLI: delete `cli/connect.ts` and its `binCli.ts` registration, and remove the Connect checks from `cli/doctor.ts`. (`cli/up.ts` and `cli/service.ts` go in Chunk 4b.)
- Also remove the `cloud/` imports from `environment/ServerEnvironment.ts`, `serverRuntimeStartup.ts`, `scheduledTasks/RelayDeliveryProof.ts`, `orchestration-v2/http.ts`, `project/http.ts`, `pullRequest/http.ts`, `triage/triageSession.ts` and `serverOwnership.ts`.
- **Keep** `packages/shared/src/relay*.ts`, `connectAuth.ts` and `packages/client-runtime/src/relay` for now: mobile still imports them, and they go in the mobile plan. Keep `packages/shared/src/remote.ts` (`buildPairingAppLink`) and `packages/tailscale`.
- Check `cloud/environmentKeys.ts` before touching it. `server.ts` uses it for environment signing, so it probably stays.

**Done when:**

- typecheck passes, and the `auth/*`, `ws.test.ts` and `cli/*pair*` tests are green;
- `fc pair`, then mobile pairing over the Tailscale IP, then a Replay turn all work;
- `grep -ri clerk apps/server/src` finds nothing.

**As done (2026-11-28):**

- Server-only cut. `/api/connect/*` stays in contracts, because web and mobile call it. `cloud/http.ts` is now a stub: `linkState` returns "not linked", `checkReachability` returns `not_linked`, and every other endpoint returns 403.
- `RelayClient` is a stub that reports `unsupported` and refuses installs, for the `cloud.*RelayClient*` RPCs.
- Guest shares read their host from a `GuestShareHost` reference, which defaults to null.
- **Deferred to Chunk 5 / the mobile plan:** the Connect-device approve/list/revoke methods in `EnvironmentAuth`, `PairingGrantStore`, `t3 auth`, and contracts. They are always empty now.
- **Pulled forward from 4b:** `cli/up.ts` (`t3 up`, `t3 status`, `t3 connect`) and `cloud/updateHandoff.ts`. `up.ts` was mostly Connect and depended on `cli/connect.ts`.
- Kept and marked `/** @public */` until the mobile plan or a later cleanup:
  - `T3_CONNECT_TROUBLESHOOTING_SECTIONS` (contracts)
  - `subagentAwaitsUser`, `layerCloudflared` (shared)
  - `readTailscaleExitNode` (tailscale)

## Chunk 4b: Run as a plain systemd user service (1 day)

The upstream managed service can't work for a fork (see the findings above), so replace it with a plain unit.

- Delete the managed-service stack:
  - `cli/{up,service}.ts` and the `__service-launcher` entry;
  - in `cloud/`: `bootService`, `pinnedRuntime`, `serviceLauncherClient`, `serviceProtocol`, `serviceProtection`, `serviceSelectionLock`, `updateHandoff`, `servicePreflight`, `userManagerOom`, `selfUpdate`, `npmRelease`;
  - the Chunk 1 update stubs stay only if an RPC still needs them.
    Check `serverOwnership.ts` and `serviceLauncher.ts` before deleting.
- Add `packaging/fc.service` (a systemd user unit) with:
  - `ExecStart=<node 26> <repo>/apps/server/dist/bin.mjs <headless serve subcommand, see binCli.ts> --base-dir %h/.fc --host <tailscale-ip> --port <port>`
  - `Restart=always`, `RestartSec=5` (if `tailscaled` isn't up yet at boot, the bind fails and systemd retries), `WorkingDirectory=%h`, `WantedBy=default.target`.

  First try `vp run build:exe` (`apps/server/scripts/cli.ts build-exe`). If it produces a single binary, point `ExecStart` at it and fnm drops out. Otherwise use the node from fnm's `default` alias.

- Exposure: same as `t3` today. Bind the server's Tailscale IP and port. Clients use `http://<tailscale-ip>:<port>` and `ws://`; the tailnet's WireGuard encrypts the link. Binding only the Tailscale IP keeps the server off the LAN.
- Setup steps (they go in the Chunk 6 README):
  1. `loginctl enable-linger $USER`
  2. copy the unit to `~/.config/systemd/user/`
  3. `systemctl --user enable --now fc`
  4. `fc pair`, once per client.

**Done when:**

- after a server reboot with nobody logged in, `systemctl --user status fc` shows it active;
- from the laptop, `curl http://<tailscale-ip>:<port>/.well-known/t3/environment` answers;
- a thread in a project under the server's home runs a `claude` turn and a `codex` turn, which shows PATH capture works under systemd;
- killing the process makes systemd restart it.

**As done (2026-11-28):** commit 331850971d.

- `build:exe` is not self-contained (it needs `client/`, `resource-monitor/` and `node_modules` beside it), so `ExecStart` runs fnm's `default` node with `dist/bin.mjs serve`. Host, port and repo path are flags in the unit, not `T3CODE_*` env vars, because agents and dev servers would inherit those.
- Kept and stubbed: `ServerSelfUpdate`/`NpmRelease` (the update RPCs still answer); `install`/`uninstall` print "not supported in fc". The install prompt on every run is gone.
- Restart after a storage reclaim: a server counts as supervised when `INVOCATION_ID` is set **and** its parent is the systemd manager, so an fc started by an agent inside the service doesn't count.
- The SSH helper still works: `home-owned` uses `isServerOwnershipHeld`, and the version compare moved into `sshHelper.ts`.
- Also deleted: `DesktopAppUpdate`, `policy/managedUpdates.ts`, `OlderBootServiceError`, the `t3 service*` feedback subjects, and the dev-runner launcher env stripping.
- Marked `/** @public */` until Chunk 5/6: 7 `packages/shared/cliRelease.ts` exports and `managedNightlyDeniedMessage` (contracts).
- Triage still names `logs/boot-service.log` as the service log (that's model-facing triage text, left unchanged). Under fc, logs go to `journalctl --user -u fc`; fix it along with the docs in Chunk 6.
- Not verified here (they need the server PC): the reboot with nobody logged in, curl from the laptop, the claude/codex turns under systemd, and the kill-and-restart.

## Chunk 5: Stop hosting web; delete `apps/web`, `apps/marketing` and Electron `apps/desktop` (1½ days)

Do this only after desktop plan Chunk 6 works (see `00-roadmap.md`), so you always have a desktop client.

- Server:
  - remove the `@t3tools/web` devDependency, the `@t3tools/web#build` dependency at `vite.config.ts:89` and the `dist/client` copy step in `scripts/cli.ts`;
  - remove `resolveStaticDir` (`config.ts:282`), `staticDir` (`cli/config.ts:418`), `layerStaticAndDevRoute` and `loadImmutableBuildAssets` (`http.ts`);
  - make unknown GETs return 404;
  - keep `/api`, `/ws`, `/oauth`, `/.well-known`, assets, attachments and MCP.
- Pairing URL: first check how mobile parses scanned QR codes and links. If it reads `…/pair#token=` as data, leave `buildPairingUrl` unchanged. Otherwise print only `buildPairingAppLink` and the QR.
- Delete `apps/web`, `apps/marketing` and `apps/desktop`. Clean up the references:
  - root `vite.config.ts` (lines 22 and 116: find who uses the `~` alias), `package.json` scripts, `knip.jsonc`, `.pnpmfile.cjs:7`;
  - `scripts/dev-runner.ts` (drop the web/desktop modes and the `VITE_DEV_SERVER_URL` it sets in `dev:server`), `check-changed.ts`, `release-smoke.ts`, `smoke-cli-archive.ts:103`, the brand-asset and i18n scripts, `build-desktop-artifact.ts`;
  - `.github/workflows/*` (delete `web-preview.yml` and `desktop-macos-preview.yml`; trim `ci.yml` and `release.yml`).
- Mobile icon sync scripts (`apps/mobile/scripts/sync-*-icons.mjs`) read from `apps/web`. Keep the icons they already generated and delete or retarget the scripts.

**Done when:**

- `vp i` and `vp run build:bundle` succeed;
- the server starts with no static-dir warning;
- `vp run check:changed` passes;
- the Chunk 0 mobile smoke still works.

**As done (2026-11-28):** commits 4d6764b5c9 and 5b34ad3503. Done before desktop plan Chunk 6 (user's call).

- The pairing URL is unchanged: mobile reads `…/pair#token=` as data. Unknown GETs return 404, `/.well-known/t3/environment` returns 200, and the server starts with no static-dir warning.
- dev-runner is server-only (no `--share`/`--built`). It still sets `VITE_DEV_SERVER_URL` as the dev-state marker, because dropping it would put dev state in `~/.t3/userdata`. Dev `pair` prints a dead URL until Chunk 1b.
- Release tooling is kept (user's call). Its staging helpers moved to `scripts/lib/stage-workspace.ts`. `release.yml` lost only its cron and the deleted manifests. Its web/marketing/desktop jobs and `resolve-nightly-release.ts` (which reads `apps/desktop/package.json`) stay for now, because the workflow only runs on `pingdotgg/t3code`.
- CI: Build runs `vp run --filter t3 build:bundle` plus build-exe. ci.yml still uses Blacksmith runners, so it probably won't run on the fork.
- The 224 exports only the web app used are deleted, along with the code that became unused with them (knip and lint passes). Overrides that still pin transitive deps (Clerk, Tailwind, lightningcss, ws) stay; only overrides whose packages are gone were dropped.
- `apps/mobile/app.config.test.ts` no longer checks the app.t3.codes association files (they lived in apps/web). Mobile's app links belong to the mobile plan.
- Leftovers: `docReaderTests` and the ci-changes owner entry still name `docs/user/t3-connect-troubleshooting.md` → `ConnectReachability.test.ts`, which Chunk 4 deleted (fix in Chunk 6 with the docs). `packages/ssh` "waits for a boot service between two servers (archive: true)" fails the same way with the original ssh sources; not caused here.
- Not verified here: the Chunk 0 mobile smoke (needs the phone).

## Chunk 6: Standalone polish and docs (½ day)

- Replace the `t3.codes` install and approve URLs in `cli/install.ts`, `cloud/servicePreflight.ts` and `packages/ssh/src/tunnel.ts` with fork-local behaviour, or remove them.
- Rewrite the parts of `AGENTS.md`, `docs/internals/{04,06,08}` and `docs/operations/00_development.md` that are no longer true (web surface, Connect, telemetry). Delete what no longer applies; don't add history notes.
- README: "run the fc server over Tailscale": `fnm use 26`, `vp i`, build, install the Chunk 4b systemd unit, run `fc pair` for each client, and log in to `claude`/`codex` on the server.

**Done when** a fresh clone can follow the README to a paired Android app, and the final strace run shows no non-provider destinations.

**As done (2026-11-28):** commit 0873085976.

- `cli/install.ts` was already a stub (Chunk 4b) and `servicePreflight.ts` was already gone. The SSH launcher keeps its archive download (user's call); its failure hint now says to put a matching `t3` on the remote PATH instead of pointing at t3.codes/install.sh.
- Triage text (with `.github/triage/PLAYBOOK.md`, which must stay byte-identical): no app.t3.codes surface, the service is the `fc` systemd user unit, and the service log is `journalctl --user -u fc` (`serviceLogPath` dropped). Evals not run (user's call).
- `docReaderTests` and the ci-changes owner entry for the Connect guide are gone.
- Docs deleted: internals 08 (analytics) and 10 (web UI), and user t3-connect-troubleshooting, telemetry and background-service. Internals 06 and operations 02/05 stay while `infra/relay` is in the tree. Rewritten: AGENTS.md, internals 04, operations 00, docs/README, and README (fc over Tailscale, unofficial-fork notice).
- Left for later: partly stale user guides (install, updating, remote-access, faq, managed-policy, secrets-1password-*, source-control, appearance) still link to the deleted pages; `packages/contracts/src/environmentHttp.ts` still links to the upstream Connect guide (mobile plan); the root `dev:share` script passes a flag dev-runner no longer has.
- Not verified here: the fresh-clone README walk-through to a paired Android app, and the strace run (strace isn't installed on this machine). Both need the server PC.

---

## Out of scope here

The Go desktop (Phase 2), the mobile cleanup (its `client-runtime/relay`, Clerk/Expo and iOS parts) and repo separation (Phase 3) are left out. Splitting `cloud/` into "service" and "Connect" folders is skipped too, because moving them buys nothing.

## Verification commands (every chunk)

- `vp run typecheck`
- `vp test run apps/server/src/{ws,http,serverRuntimeStartup,bootstrap}.test.ts apps/server/src/cli/config.test.ts` plus the tests for the files the chunk touched
- `vp run check:changed` before committing
- The Chunk 0 smoke (isolated server → `pair` → Android → Replay turn) and the strace network check
