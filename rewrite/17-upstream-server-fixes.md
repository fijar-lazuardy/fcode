# 17 — Upstream server fixes

Status: **ported 2026-12-31**. What was taken from T3 Code's server since the fork (late November 2026), up
to upstream `440c70021` (2026-12-30), for Claude, Codex, OpenCode and Antigravity, and what was left.

About 4,700 upstream fixes touch the server. They were first chosen by title. In a second pass over 320
provider, security and sync fixes about 45 diffs were read, so **the rest were judged by title only**. No
sync fix stood out, which does not prove there is none.

Everything was ported by hand, with a test that fails without it. None was tried with a live provider.

## Ported

| Commit       | What it fixes                                                              | Upstream   |
| ------------ | -------------------------------------------------------------------------- | ---------- |
| `5b961e3da5` | worktree handoffs below Full access no longer run repository hooks         | b2b382bec7 |
| `27d791b5c1` | checkpoint ref updates no longer run repository hooks                      | cd0bfd7031 |
| `1d2c133028` | a full disk no longer blocks a thread until restart                        | 7140aefc5f |
| `1f949347b3` | saving works again after the SQLite writer thread stops                    | 09b08ceff8 |
| `ea5eadc268` | storage cleanup keeps worktrees with a paused merge, cherry-pick or revert | 443f507501 |
| `45580e1442` | a queued message starts after a checkpoint capture gives up                | 527abfe31e |
| `7074533e3e` | Stop or turn end clears pending approval cards                             | 586c0fcf58 |
| `d6f3a72f3f` | setup scripts run only when project commands are permitted                 | 9f28d61c0d |
| `c2402d5305` | idle cleanup no longer kills silent background work after four hours       | 926a41f7f0 |
| `51aa35e127` | one damaged row no longer hides waiting subagent results                   | 05d5be1e7f |
| `47ab394d5d` | add Claude Opus 5.6 and Sonnet 5.6                                         | 4c102a8ba  |
| `845645e9e2` | type the linked thread fixture                                             | 9f28d61c0d |
| `416cf4074b` | Claude resume no longer fails after stopping a turn that took a steer      | 756baf87ad |
| `e163458f5e` | after an undo, a restart mid-turn keeps that turn's work                   | 9a655d116b |
| `b0fd5f5427` | undo works after stopping Claude mid-thinking                              | 5ea928fe36 |
| `0fbdca1400` | a Claude turn fails 10 minutes after its latest retry, not its first       | 5dea97de40 |
| `d7204499a0` | a missing Claude conversation no longer starts an empty background turn    | aadf2c577c |
| `5e8383835a` | Codex no longer loses a prompt when Stop lands early                       | 1d015a3794 |
| `352f4c0446` | a Codex turn accepted during Stop stays stoppable                          | 8b306d5d8f |
| `eb20417b12` | a Codex follow-up dropped by Stop no longer looks delivered                | 7ad756c5ca |
| `c5fec80b7e` | one slow Codex resume no longer stalls other threads                       | 4ef6a3c2e5 |
| `53006689c8` | Codex threads start, resume and fork at the selected effort                | 6ea7252818 |
| `d65e5789ab` | Stop ends a turn OpenCode dropped without an event                         | 5893e0b6d6 |
| `91f3a1a2bd` | an OpenCode command that asks a question no longer deadlocks               | f46957a76b |
| `68644c4504` | OpenCode tool calls stay in their thread when a model repeats call IDs     | ca66edeb4b |
| `534b746c0f` | OpenCode no longer loses a prompt when Stop lands early                    | cc61cdb1e4 |
| `a25185ef83` | a message sent as an Antigravity turn ends is no longer lost               | 089d27e2fc |
| `1a3c2e12cc` | a network drop no longer ends an Antigravity turn                          | 9b4f3fb3c6 |
| `d41ae82faf` | a finished Antigravity reply is no longer recorded as failed               | 2a7b91ba93 |
| `bb8f14b9a7` | an Antigravity thread no longer fails forever on oversized saved media     | 34e6e0e058 |

## Left for later, most important first

| Upstream                                                                                       | What is wrong here                                                                                          | Why not now                                                       |
| ---------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| 296f22ae5a, c9a7cf079f, 107963d815, 8c250e67f4, e18f0ff0d6, ed36ac08af, ebfac67b9a, 9d5b629c2b | Undo could delete local files that Git ignores: **fixed here in our own way** (`checkpointIgnoredFiles.ts`) | Upstream's faster restore of only the changed paths is not ported |
| 7391f5ddcd                                                                                     | A delegated task's result is lost if its lead fails to wake                                                 | 403 lines; after the next row                                     |
| fb7413cc8c, 594b8235ec                                                                         | A subagent's result sent into a turn but never read is not sent again                                       | About 200 lines in the orchestrator                               |
| 997b50ac58                                                                                     | If a worktree cannot be made, later messages run in the main checkout                                       | About 100 lines and new state                                     |
| db6b8872a3, 8308bf4e07, c2c02575a1, e970d68534                                                 | No server guard when deleting a thread whose worktree another thread uses                                   | Upstream's guard was not found                                    |
| c4d0e05d96                                                                                     | A push below Full access runs the repository's hooks unasked                                                | Spans contracts, Git and MCP                                      |
| 2325ccf6ae                                                                                     | After Antigravity dies, every later message in the thread fails                                             | 144 lines                                                         |
| 24839dbcdf                                                                                     | Codex child threads stop updating after a server restart                                                    | 307 lines                                                         |
| 28f2c2db5c                                                                                     | Claude and Codex hang after the server's own network changes                                                | 310 lines, every adapter                                          |
| d20571f9b9, 0bac1d9c20                                                                         | Moving a thread between two Codex accounts                                                                  | 481 lines, rare                                                   |
| 5257ccfb31, b4500d7460, f0471c8639, 0e3fe6f905                                                 | Small Codex, Antigravity and OpenCode leftovers                                                             | Rare                                                              |

## Skipped

- **Not affected:** 80e9d12fb7, bb7885f76d.
- **Depends on what we do not have:** ff56ad18d3, 53ec244017, and the migration and update fixes
  (a8c16f1c88, 8a35ffa0c4, 266d397f0d, f307d7f133).
- **Rebuilt upstream around another design:** worktree removal (563a6821b7, ee28683832, 0d413237bc).
- **Low value for one user:** 25281fba6b, 82f22ef115, 776ba4e3bf, ba05524fe9, 153671166c, 9d49d083a1.
- **By title only:** web, mobile, relay, telemetry, guest links, terminal, browser, voice, Windows, other providers.

## Not opened, worth a look next time

Codex 95b847df76, dd6b97ae2f, f5f318d2e5, 0d192b7397, 63de895986. OpenCode 7cca5af2d7, ffb1997636,
e5960c0ba5. Antigravity 87e2855112, 70a2ec50d1, a578058a97. Server and sync 44579fcd04, 3882b93fc7.
