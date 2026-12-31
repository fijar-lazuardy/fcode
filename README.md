# Lokal

**Lokal is an unofficial fork of [T3 Code](https://github.com/pingdotgg/t3code). It is not affiliated with, endorsed by, or maintained by T3 Tools, Inc.** See [TRADEMARK.md](./TRADEMARK.md).

Lokal runs the coding agents on one machine (the server) and lets your other devices drive them over your network or Tailscale. It works with Claude Code, Codex, Cursor, OpenCode, Grok Build, Antigravity, Kiro, Pi, Muse Code, fx, and any [ACP](./docs/user/providers-acp.md) agent that is installed and signed in on the server.

Its main feature is [agent teams](./docs/user/agent-teams.md): you talk to one lead agent, and it hands research, coding and review to the models you picked, from any provider you are signed in to. For example, Claude can lead while Gemini writes the code and Codex reviews it.

Lokal sends no product telemetry. Besides your agents' own providers, the server only fetches model lists and prices from GitHub, and, if you set up [phone notifications](docs/user/mobile-notifications.md), sends them through your own Firebase project. Agent feedback stays on the server.

## Install the server

The server runs on Linux x64 or ARM64 with systemd. Run this as the user your agents should run as (once a release is published):

```sh
curl -fsSL https://github.com/fijar-lazuardy/lokal/releases/latest/download/install.sh | bash
```

It downloads a ready-made server, checks it, links `lokal` into `~/.local/bin` and starts it as a systemd user service on your Tailscale IP, port 13780. Without Tailscale it asks for a host, and Enter means `127.0.0.1`. To pick them yourself, end the command with `| bash -s -- --host <ip> --port <port>`.

Then sign in to the agents on the server as that user (for example `claude auth login` or `codex login`), and pair each device with `lokal pair`. Each link works once.

The server and your devices talk over plain HTTP. Keep them on one tailnet or another network you trust.

To install the desktop app, add `-s -- desktop` after `bash` on Linux, or download it from the [releases page](https://github.com/fijar-lazuardy/lokal/releases). See the [desktop README](./desktop/README.md).

### Change the address

```sh
lokal service status
lokal service set --host <ip> --port <port>
```

`set` restarts the service and goes back to the old address if the server does not come up. Paired devices need the new address. Read the logs with `journalctl --user -u lokal -f`.

### Update and uninstall

Rerun the install command to update. It keeps your address and data, and goes back to the previous version if the new server does not come up. To uninstall:

```sh
curl -fsSL https://github.com/fijar-lazuardy/lokal/releases/latest/download/install.sh | bash -s -- --uninstall
```

Your data stays in `~/.lokal`.

## Install from source

With Node 26 (through [fnm](https://github.com/Schniz/fnm)) and [Vite+](https://viteplus.dev/guide/) installed:

```sh
git clone https://github.com/fijar-lazuardy/lokal.git ~/lokal
cd ~/lokal
packaging/install.sh
```

The script builds the checkout, links `lokal` and sets up the same service; `--host` and `--port` work here too. Then pair each device with `lokal pair`. To update, `git pull` and run it again. If Rust is installed, `vp run build:resource-monitor` also builds the process monitor, which shows per-process CPU and memory.

## Documentation

- [Agent teams](./docs/user/agent-teams.md)
- [Pair your devices](./docs/user/remote-access.md)
- [Permission modes](./docs/user/permission-modes.md)
- [Source control](./docs/user/source-control.md)
- [All docs](./docs/README.md)

To work on Lokal itself, start with the [development runbook](./docs/operations/00_development.md#first-checkout) and the [architecture overview](./docs/internals/01_architecture.md).

## License

The source code is licensed under the [MIT License](./LICENSE). The license does not cover T3 Tools, Inc.'s trademarks or branding. See [TRADEMARK.md](./TRADEMARK.md).
