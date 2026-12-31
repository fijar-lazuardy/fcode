# Lokal docs

## Using Lokal

Start here:

- [Install Lokal](./user/install.md)
- [Remote access and pairing](./user/remote-access.md)
- [Agent teams](./user/agent-teams.md)
- [Updating Lokal](./user/updating.md)

Work with agents:

- [Working with threads](./user/thread-sidebar.md)
- [Messages and context](./user/composer.md)
- [Permission modes](./user/permission-modes.md)
- [Source control](./user/source-control.md)
- [Project settings](./user/project-settings.md)
- [Projects with several repositories](./user/multi-repo-projects.md)
- [Visual replies](./user/html-renders.md)
- [Files in question answers](./user/question-attachments.md)
- [Prompt links](./user/prompt-links.md)
- [Workflows](./user/workflows.md)
- [Scripts and outside agents](./user/outside-agents.md)
- [Portable handoffs](./user/portable-handoffs.md)

Set it up your way:

- [Usage and limits](./user/usage.md)
- [Mobile notifications](./user/mobile-notifications.md)
- [Voice input](./user/voice-input.md)
- [Terminal](./user/terminal.md)
- [Devices](./user/devices.md)
- [MCP servers and skills](./user/tools.md)
- [Secrets](./user/secrets.md)
- [Text generation models](./user/text-generation.md)
- [Appearance](./user/appearance.md)
- [Keyboard shortcuts](./user/keybindings.md)
- [Managed policy](./user/managed-policy.md)
- [Triage an issue](./user/triage.md)
- [Threads from T3 Code V1](./user/thread-migration.md)
- [Open source licenses](./user/open-source-licenses.md)

Providers: [Claude](./user/providers-claude.md) · [Codex](./user/providers-codex.md) · [Antigravity](./user/providers-antigravity.md) · [Cursor](./user/cursor.md) · [OpenCode](./user/providers-opencode.md) · [Kiro](./user/providers-kiro.md) · [Pi](./user/providers-pi.md) · [Muse Code](./user/providers-muse.md) · [fx](./user/providers-fx.md) · [ACP agents](./user/providers-acp.md)

---

## Working on Lokal

Start with the [development runbook](./operations/00_development.md),
[contribution policy](../CONTRIBUTING.md), and [trademark policy](../TRADEMARK.md).

Internal docs preserve architectural decisions, trust boundaries, conventions, and cross-cutting
traps that the source alone does not explain. Most code changes do not need an internal
documentation update. Follow the [documentation rules](../AGENTS.md#documentation) before adding
anything.

### Internals (in reading order)

- [00 · Glossary](./internals/00_glossary.md)
- [01 · Architecture](./internals/01_architecture.md)
- [02 · Effect services](./internals/02_effect-services.md)
- [03 · Providers](./internals/03_providers.md)
- [04 · Environment auth](./internals/04_environment-auth.md)
- [05 · Remote environments](./internals/05_remote.md)
- [06 · T3 Connect](./internals/06_t3-connect.md)
- [07 · Server updates](./internals/07_server-updates.md)
- [09 · Connection runtime](./internals/09_connection-runtime.md)
- [11 · Mobile layout](./internals/11_mobile-layout.md)
- [12 · Mobile navigation](./internals/12_mobile-navigation.md)
- [13 · Mobile development lifecycle](./internals/13_mobile-development.md)
- [14 · Translating the UI (i18n)](./internals/14_i18n.md)
- [15 · Testing](./internals/15_testing.md)
- [16 · Performance regression checks](./internals/16_performance-regressions.md)
- [17 · Scripts](./internals/17_scripts.md)

### Runbooks

- [00 · Development and local builds](./operations/00_development.md)
- [01 · Dev container](./operations/01_devcontainer.md)
- [02 · T3 Connect setup](./operations/02_connect-setup.md)
- [03 · Release](./operations/03_release.md)
- [04 · Observability](./operations/04_observability.md)
- [05 · Relay observability](./operations/05_relay-observability.md)
- [06 · Lokal releases](./operations/06_lokal-release.md)
