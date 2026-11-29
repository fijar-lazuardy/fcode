# fc — Roadmap

## Target setup

```
            ┌──────────────── tailnet ─────────────────┐
  laptop ───┤                                          │
  gaming PC ┤   http/ws://<tailscale-ip>:<port>   ──►  server PC
  Android ──┤                                          │   fc (systemd user service, --host <tailscale-ip>)
            └──────────────────────────────────────────┘   claude / codex CLIs, logged in
                                                           projects on the server's disk, ~/.fc state
```

- **Server**: runs `fc` all the time, starts at boot (linger), restarts on crash. Every agent, project, worktree and provider login lives here. It binds its Tailscale IP and port, the same as `t3` today. No Tailscale Serve and no MagicDNS (the tailnet uses its own DNS).
- **Clients**: never run agents. They pair once with the link from plain `fc pair`, browse the server's disk to add projects, and drive turns. Several clients can be connected at once, each with its own revocable session.

## Build order

| Step | Plan / chunks                         | Result                                                                                                                                                                          |
| ---- | ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1    | `01-server-plan.md` Chunks 0 → 4b     | `fc` stripped (no telemetry, Connect, Clerk, feedback or guest links), renamed, running under systemd on the server. The Electron app and Android still work as remote clients. |
| 2    | `02-desktop-plan.md` Chunks 0 → 6     | The Go/MyGo client can pair, add projects, stream turns, approve and interrupt. **Chunk 0 is a go/no-go gate.**                                                                 |
| 3    | `01-server-plan.md` Chunks 5 → 6      | Web, marketing and Electron deleted; README and docs updated.                                                                                                                   |
| 4    | `02-desktop-plan.md` Chunks 7 → 8     | Settings, worktree option, device revoke, packaging, RAM check.                                                                                                                 |
| 5    | `03-mobile-plan.md` (not written yet) | Remove Clerk, Connect and iOS from Android; then delete the shared `relay*.ts` the server plan had to keep; rename the wire strings from `t3` to `fc`.                          |
| 6    | Later                                 | The complete rewrite in a separate repo.                                                                                                                                        |

Minimum working setup = steps 1 and 2.
