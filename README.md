# fc

fc is an unofficial fork of [T3 Code](https://github.com/pingdotgg/t3code). It is not affiliated with or endorsed by T3 Tools, Inc.

fc runs the coding agents on one machine (the server) and lets your other devices drive them over Tailscale. It works with Claude Code, Codex, Cursor, OpenCode, Grok Build, Antigravity, Kiro, Pi, Muse Code, fx, and any [ACP](./docs/user/providers-acp.md) agent that is installed and signed in on the server.

fc sends no product telemetry. Besides your agents' own providers, the server only fetches model lists and prices from GitHub. Agent feedback stays on the server.

## Run the fc server over Tailscale

These steps are for a Linux server running systemd. The server and every client must be on the same tailnet. fc binds the server's Tailscale IP directly, so you don't need Tailscale Serve or MagicDNS.

### 1. Build

Install [fnm](https://github.com/Schniz/fnm) and [Vite+](https://viteplus.dev/guide/), then clone fc to `~/fc` and build the server:

```sh
fnm install 26 && fnm default 26
git clone <fc repo url> ~/fc
cd ~/fc
fnm use 26
vp i
vp run --filter t3 build:bundle
```

The build writes `apps/server/dist/bin.mjs`. Link it onto your PATH as `fcode`, the fc command (plain `fc` is a shell builtin):

```sh
mkdir -p ~/.local/bin
ln -sf ~/fc/apps/server/dist/bin.mjs ~/.local/bin/fcode
```

If Rust is installed, `vp run build:resource-monitor` also builds the process monitor, which shows per-process CPU and memory. fc runs without it.

### 2. Install the systemd user service

```sh
loginctl enable-linger $USER
mkdir -p ~/.config/systemd/user
cp packaging/fc.service ~/.config/systemd/user/
```

Edit `ExecStart` in `~/.config/systemd/user/fc.service`:

- `--host` is the server's Tailscale IP (`tailscale ip -4`).
- `--port` is any free port.
- The other paths are already right if you cloned to `~/fc` and use fnm's `default` Node.

Pass settings as flags, not `T3CODE_*` environment variables, because every agent fc starts would inherit them. Then start it:

```sh
systemctl --user daemon-reload
systemctl --user enable --now fc
systemctl --user status fc
```

Lingering keeps fc running after you log out and starts it at boot. Read its logs with `journalctl --user -u fc -f`.

### 3. Sign in to the agents on the server

fc drives the agent CLIs as the server's user, so sign in to them on the server as that user. For example, run `claude auth login` for [Claude Code](https://claude.com/product/claude-code) or `codex login` for [Codex CLI](https://developers.openai.com/codex/cli). The provider guides in [the docs](./docs/README.md) have the steps for each agent.

### 4. Pair each client

Run this on the server once per client, then scan or open the link it prints:

```sh
fcode pair
```

Each pairing link works once. Run `fcode pair` again for the next device. fc keeps its state in `~/.fc`.

### Update

```sh
cd ~/fc
git pull
vp i
vp run --filter t3 build:bundle
systemctl --user restart fc
```

## Documentation

- [Permission modes](./docs/user/permission-modes.md)
- [Source control](./docs/user/source-control.md)
- [Connect outside agents over MCP](./docs/user/outside-agents.md)
- [All docs](./docs/README.md). Some user guides still describe upstream T3 Code features that fc removed.

To work on fc itself, start with the [development runbook](./docs/operations/00_development.md#first-checkout) and the [architecture overview](./docs/internals/01_architecture.md).

## License

The source code is licensed under the [MIT License](./LICENSE). The license does not cover T3 Tools, Inc.'s trademarks or branding. See [TRADEMARK.md](./TRADEMARK.md).
