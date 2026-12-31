# fcode

**fcode is an unofficial fork of [T3 Code](https://github.com/pingdotgg/t3code). It is not affiliated with, endorsed by, or maintained by T3 Tools, Inc.** See [TRADEMARK.md](./TRADEMARK.md).

fcode runs the coding agents on one machine (the server) and lets your other devices drive them over Tailscale. It works with Claude Code, Codex, Cursor, OpenCode, Grok Build, Antigravity, Kiro, Pi, Muse Code, fx, and any [ACP](./docs/user/providers-acp.md) agent that is installed and signed in on the server.

fcode sends no product telemetry. Besides your agents' own providers, the server only fetches model lists and prices from GitHub, and, if you set up [phone notifications](docs/user/mobile-notifications.md), sends them through your own Firebase project. Agent feedback stays on the server.

## Install the server

The server runs on Linux x64 or ARM64 with systemd. Run this as the user your agents should run as:

```sh
curl -fsSL https://github.com/fijar-lazuardy/fcode/releases/latest/download/install.sh | bash
```

It downloads a ready-made server, checks it, links `fcode` into `~/.local/bin` and starts it as a systemd user service on your Tailscale IP, port 13780. Without Tailscale it asks for a host, and Enter means `127.0.0.1`. To pick them yourself, end the command with `| bash -s -- --host <ip> --port <port>`.

Then sign in to the agents on the server as that user (for example `claude auth login` or `codex login`), and pair each device with `fcode pair`. Each link works once.

The server and your devices talk over plain HTTP. Keep them on one tailnet or another network you trust.

To install the desktop app, add `-s -- desktop` after `bash` on Linux, or download it from the [releases page](https://github.com/fijar-lazuardy/fcode/releases). See the [desktop README](./desktop/README.md).

### Change the address

```sh
fcode service status
fcode service set --host <ip> --port <port>
```

`set` restarts the service and goes back to the old address if the server does not come up. Paired devices need the new address. Read the logs with `journalctl --user -u fcode -f`.

### Update and uninstall

Rerun the install command to update. It keeps your address and data, and goes back to the previous version if the new server does not come up. To uninstall:

```sh
curl -fsSL https://github.com/fijar-lazuardy/fcode/releases/latest/download/install.sh | bash -s -- --uninstall
```

Your data stays in `~/.fcode`.

## Install from source

With Node 26 (through [fnm](https://github.com/Schniz/fnm)) and [Vite+](https://viteplus.dev/guide/) installed:

```sh
git clone https://github.com/fijar-lazuardy/fcode ~/fcode
cd ~/fcode
packaging/install.sh
```

The script builds the checkout, links `fcode` and sets up the same service; `--host` and `--port` work here too. Then pair each device with `fcode pair`. To update, `git pull` and run it again. If Rust is installed, `vp run build:resource-monitor` also builds the process monitor, which shows per-process CPU and memory.

## Documentation

- [Permission modes](./docs/user/permission-modes.md)
- [Source control](./docs/user/source-control.md)
- [Connect outside agents over MCP](./docs/user/outside-agents.md)
- [All docs](./docs/README.md). Some user guides still describe upstream T3 Code features that fcode removed.

To work on fcode itself, start with the [development runbook](./docs/operations/00_development.md#first-checkout) and the [architecture overview](./docs/internals/01_architecture.md).

## License

The source code is licensed under the [MIT License](./LICENSE). The license does not cover T3 Tools, Inc.'s trademarks or branding. See [TRADEMARK.md](./TRADEMARK.md).
