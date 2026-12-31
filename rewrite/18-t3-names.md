# Renaming the internal T3 names

Written 2026-12-31, after fcode became Lokal. Nothing here has started.

The first round renamed only what was called fcode. This is the plan for what is still called T3
inside. The aim is to rename what a user or an admin can meet, and to be honest about what the
rest would cost.

## How much there is

Counted on `chore/rebrand` with `git grep`, without `.repos/`:

| Name                            | Files | Uses  |
| ------------------------------- | ----- | ----- |
| `@t3tools/*` packages           | 2,928 | 7,230 |
| `T3CODE_*` and `T3_*` variables | 326   | 1,871 |
| `t3_*` tools and metrics        | 237   | 1,496 |
| `t3code/*` lint rules           | 187   |       |
| `t3-code` MCP server key        | 140   |       |

The variables are 374 different names; 172 files use the `T3CODE_` ones.

## Recommendation

Do stages 1 and 2. Do stage 3 only if the names on the wire bother you. Leave the rest.

Stages 1 and 2 cover what people type, commit to their projects or see in `systemctl`. The rest is
invisible to users, touches thousands of files, and makes upstream code harder to compare. Upstream
fixes are ported by hand ([17](17-upstream-server-fixes.md)), so a rename causes no merge conflicts,
but each ported fix would need its names translated.

## Stages

Each stage is one pull request that can be reverted.

1. **Settings people write.** `LOKAL_*` variables win, `T3CODE_*` still work. `lokal.json` and
   `.lokal/` in a project win, `t3.json` and `.t3/` still work. New temporary branches are
   `lokal/*`; clean-up knows `t3/*` and `t3code/*` too. Setup scripts and agents get both
   `LOKAL_*` and `T3_*` variables.
2. **What the system shows.** systemd slices and scopes, and the `t3-resource-monitor` binary.
   On start, the server must also stop agents left in the old slice, or they keep running.
3. **Names on the wire (optional).** `/.well-known/t3/environment`, the `x-t3-*` and `t3-*`
   headers, cookies, token types and the peer-link name. Three steps, in this order:
   1. Every server accepts both names and says that it does.
   2. The desktop app, phone app and linked servers use the new name when the server knows it.
   3. The old name goes away only when every machine is updated. It costs little to keep.
4. **Metrics.** One go, together with any dashboard that reads them.
5. **MCP server key and `t3_*` tools.** Not recommended. Saved permissions
   (`mcp__t3-code__*`), running provider sessions and old transcripts depend on them, and models
   have to be tested again with the paid evals. Old names must stay readable forever.
6. **Lint plugin, mobile native modules, `@t3tools/*`.** Not recommended. If wanted, use a script
   with an exact rename table that can also run in reverse, so upstream patches can be translated.
   Native modules also need a new phone build.

## What never changes

- `LICENSE`, the policy text in `TRADEMARK.md`, and the credit to T3 Code.
- `.repos/`, the older files in this folder, and recorded test fixtures.
- Names already stored: migration names, event types, and the checkpoint refs
  `refs/t3/orchestration-v2/checkpoints`. Renaming those would break undo for older threads.
- Reading `t3-thread://` and `t3code://` links, which are in old messages.

## Check before starting

- Take five fixes from [17](17-upstream-server-fixes.md) and translate them with the rename table.
  If more than one in ten hunks fails because of names, stop at stage 2.
- List every machine that runs a server or a client, and update servers first.

## Questions for you

1. Will you keep taking fixes from T3 Code in the next 6 to 12 months? If not, stage 6 gets cheaper.
2. Will Lokal ever run its own relay? If not, delete `infra/relay` and `infra/task-cache` instead
   of renaming them.
3. Do you use dashboards, or MCP clients outside Lokal, that rely on the old names?
