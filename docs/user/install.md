# Install Lokal

Lokal runs your coding agents on one machine, the server. You control them from the desktop app or
your phone, which can be on that machine or anywhere else that reaches it.

1. [Install the server](#server) on the machine that has your code.
2. [Sign in to your agents](#providers) there.
3. Install the [desktop app](#desktop-app), the [phone app](#mobile-app), or both.
4. [Pair them](./remote-access.md#pair-a-device) with `lokal pair`.

Lokal is an unofficial fork of T3 Code. Installers and store apps published for T3 Code install T3
Code, not Lokal.

## Server

The server runs on Linux (x64 or ARM64) with systemd. Run this as the user your agents should work as:

```sh
curl -fsSL https://github.com/fijar-lazuardy/lokal/releases/latest/download/install.sh | bash
```

It downloads the server, adds the `lokal` command and starts the server as a service. It listens on your
Tailscale IP, port 13780; without Tailscale it asks for an address. To choose yourself, end the command
with `| bash -s -- --host <ip> --port <port>`.

Your data is in `~/.lokal`. `lokal service uninstall` removes the service and keeps that data.

### Set environment variables

Some guides tell you to set a variable in the server's environment. Run:

```sh
systemctl --user edit lokal
```

Add the variable under `[Service]`:

```ini
[Service]
Environment=NAME=value
```

Save, then run `systemctl --user restart lokal`. Updates keep this file.

## Desktop app

On Linux, with GTK 4.14 or later:

```sh
curl -fsSL https://github.com/fijar-lazuardy/lokal/releases/latest/download/install.sh | bash -s -- desktop
```

On macOS, download `lokal-desktop-macos.zip` from the
[releases page](https://github.com/fijar-lazuardy/lokal/releases/latest), unzip it and move the app to
`/Applications`. It isn't notarized, so the first time, right-click it and choose **Open**.

The releases page also has `.deb` and `.rpm` packages. The [desktop README](../../desktop/README.md) has
more on both systems.

## Mobile app

Build the Android app from source and install it on a connected phone:

```sh
git clone https://github.com/fijar-lazuardy/lokal.git ~/lokal
cd ~/lokal
scripts/build-apk.sh --install
```

The [mobile README](../../apps/mobile/README.md) covers the tools you need. The iPhone app is untested.
To be told when an agent needs you, set up
[notifications](./mobile-notifications.md) before you build.

## Install from source

You need Node 26, for example through [fnm](https://github.com/Schniz/fnm), and
[Vite+](https://viteplus.dev/guide/). The desktop app needs [Go 1.27 or later](https://go.dev/dl/).

```sh
git clone https://github.com/fijar-lazuardy/lokal.git ~/lokal
cd ~/lokal
packaging/install.sh         # the server
desktop/scripts/install.sh   # the desktop app, on Linux
```

## Providers

Install and sign in to each agent on the server's machine, as the user that runs Lokal. Then open
**Settings → Providers** in the app, pick the server, and turn the provider on.

| Provider            | Install and authenticate                                                                                                                                  |
| ------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Codex               | [Connect with ChatGPT](./providers-codex.md#connect-with-chatgpt), or install [Codex CLI](https://developers.openai.com/codex/cli) and run `codex login`. |
| Claude              | Install [Claude Code](https://claude.com/product/claude-code), then run `claude auth login`.                                                              |
| Cursor              | Install [Cursor CLI](https://cursor.com/cli), then run `agent login`.                                                                                     |
| Grok Build          | Install [Grok Build CLI](https://x.ai/cli), then run `grok login`.                                                                                        |
| Kiro                | Install [Kiro CLI](https://kiro.dev/docs/cli/), then run `kiro-cli login`.                                                                                |
| OpenCode            | Install [OpenCode](https://opencode.ai), then run `opencode auth login`.                                                                                  |
| Antigravity         | Install and sign in with Google from Lokal's provider settings.                                                                                           |
| Pi                  | Install [Pi](./providers-pi.md#set-up-pi) with Node.js 22.19 or newer, then run `pi` and `/login`.                                                        |
| Muse Code           | Install [Muse Code](https://dev.meta.ai/docs/muse-code) on the server, run `muse login`, then enable it in Settings → Providers.                          |
| fx                  | Install [fx](https://fx.sh) with `curl -fsSL https://fx.sh/setup.sh \| bash`, then run `fx login`.                                                        |
| ACP Registry agents | Add GitHub Copilot and other [ACP agents](./providers-acp.md#add-an-agent) from **Settings → Providers**.                                                 |

Provider CLIs must be on the server's `PATH`. If Lokal cannot find one, set its
**Program** in provider settings, especially when using a version manager.
Cursor's executable is `cursor-agent`, although its login command is
`agent login`. Codex connected through ChatGPT and Antigravity can use their
managed runtimes without a `PATH` entry.

Lokal warns when a provider version has known compatibility problems with your
release. Check **Settings → Providers** on that environment for the recommended
version or range. When its package manager supports installing a specific version,
you can install the recommendation there. Otherwise use the provider's installer
on the environment's machine. An unlisted version is unverified.

To update a provider CLI, see [Update provider CLIs](./updating.md#update-provider-clis).

The managed runtimes for Antigravity and for Codex connected through ChatGPT
first install the release Lokal tested. When Lokal finds a newer compatible
release, their setup in **Settings → Providers** offers an update.

Add another provider instance for a separate account or configuration. Each
instance can have its own environment variables, such as API keys or a custom
base URL. Mark secret values as sensitive; after saving, Lokal does not display
their original values.

For provider-specific setup and accounts, see [Codex](./providers-codex.md),
[Claude](./providers-claude.md), [OpenCode](./providers-opencode.md),
[Antigravity](./providers-antigravity.md), [Kiro](./providers-kiro.md),
[Pi](./providers-pi.md), [Muse Code](./providers-muse.md), [fx](./providers-fx.md), and
[ACP Registry agents](./providers-acp.md).

### Provider check timeouts

If a provider works in its CLI but Lokal reports a timeout while checking it, allow more time.
[Set a variable](#set-environment-variables) for it, such as `T3CODE_CODEX_PROBE_TIMEOUT_MS=60000` for
60 seconds.

Each variable extends that provider's readiness-probe deadlines; a phase whose
default is already longer keeps its default. Providers with several phases can
take longer than one deadline in total. Values must be whole milliseconds no
greater than 2147483647; unset or invalid values keep the defaults.

| Provider            | Environment variable                   |
| ------------------- | -------------------------------------- |
| Codex               | `T3CODE_CODEX_PROBE_TIMEOUT_MS`        |
| Claude              | `T3CODE_CLAUDE_PROBE_TIMEOUT_MS`       |
| Cursor              | `T3CODE_CURSOR_PROBE_TIMEOUT_MS`       |
| Antigravity         | `T3CODE_ANTIGRAVITY_PROBE_TIMEOUT_MS`  |
| Grok                | `T3CODE_GROK_PROBE_TIMEOUT_MS`         |
| Kiro                | `T3CODE_KIRO_PROBE_TIMEOUT_MS`         |
| fx                  | `T3CODE_FX_PROBE_TIMEOUT_MS`           |
| Pi                  | `T3CODE_PI_PROBE_TIMEOUT_MS`           |
| Muse Code           | `T3CODE_MUSE_PROBE_TIMEOUT_MS`         |
| OpenCode            | `T3CODE_OPENCODE_PROBE_TIMEOUT_MS`     |
| ACP Registry agents | `T3CODE_ACP_REGISTRY_PROBE_TIMEOUT_MS` |

Longer deadlines also take longer to report a stalled check. These overrides
cover readiness and discovery, including OpenCode server startup. Usage and
config enrichment retain their own shorter limits. Turn execution, package
installation, update checks, and shutdown limits keep their existing behavior.

## Next steps

- [Pair your devices](./remote-access.md): connect the desktop app and your phone.
- [Agent teams](./agent-teams.md): let several models work on one task.
- [Working with threads](./thread-sidebar.md): start tasks and organize parallel work.
- [Permission modes](./permission-modes.md): choose when agents ask before acting.
