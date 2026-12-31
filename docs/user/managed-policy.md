# Managed policy

A managed policy lets an administrator set rules for Lokal on a machine that others use: which providers may
run, the broadest permission mode, and settings nobody can change. The server enforces it for every app that
connects.

If you run Lokal for yourself, you don't need one.

## Roll out a policy

1. Write the policy as JSON. Start from the [example](#write-a-policy).
2. Run `lokal policy check policy.json`. It says what the policy will do, or what is wrong with it.
3. Copy it to `/etc/t3code/policy.json` on the server. Only administrators should be able to write there.
4. Restart the server with `systemctl --user restart lokal`, which interrupts running agents. The server reads
   the policy only when it starts.
5. Run `lokal policy show`. It says whether the running server loaded the policy.

To change a policy, replace the file and restart. To remove it, delete the file and restart; users get back
the settings they had.

## Write a policy

```json
{
  "schemaVersion": 1,
  "organization": "Example Corp",
  "supportUrl": "https://it.example.com/lokal",
  "settings": {
    "defaultRuntimeMode": { "value": "approval-required", "locked": false },
    "enableAgentBrowserAccess": { "value": false, "locked": true }
  },
  "limits": {
    "maxRuntimeMode": "auto-accept-edits",
    "providers": { "allowedDrivers": ["claudeAgent", "codex"] }
  }
}
```

`schemaVersion` and `organization` are required. The apps name the organization beside each control that the
policy locks, with a link to `supportUrl` if you set one. [`settings`](#settings) sets defaults and locks, and
[`limits`](#limits) restricts what Lokal may do.

Every user on the machine can read the policy, so don't put passwords or keys in it.

## When Lokal refuses to start

Lokal refuses to start with a policy it can't fully enforce, such as one it can't read, or one with a setting
it doesn't know. The error says what is wrong, and `lokal policy check` finds the same problems before you
roll a policy out. A policy written for a newer version can hold keys that an older one refuses, so update
Lokal first.

## Settings

Each key under `settings` is a setting's path in the server's `settings.json`, such as
`storageCleanup.logsAfterDays`. Run `lokal policy settings` to list every path a policy can manage,
with its default.

- `"locked": false` sets a default. It applies wherever the user has not chosen a value of their
  own, and users can change it.
- `"locked": true` sets the value. Users and agents cannot change it, in Settings or in a project's
  settings, and Settings shows the control as managed by your organization. Removing the policy
  brings back the user's own value.

A few settings need care:

- A default cannot add an entry, such as a provider instance, because users could never remove it.
  Lock the entry instead, or set provider fields with [`providers.instances`](#providers).
- A setting that can be empty, such as `defaultModelSelection`, is managed as a whole. You cannot
  manage one field inside it.
- `defaultRuntimeMode` cannot be broader than [`maxRuntimeMode`](#permission-modes).
- `worktreeCleanup`, which projects can also set, overrides the `worktree` rules in
  `storageCleanup`. Lock it along with those rules; Lokal refuses a policy that locks only the
  rules.
- `observability` cannot be managed. Its OTLP endpoints come from each user's environment
  variables and settings file, which a policy cannot override.
- Manage `idleCompaction`, not the older `compactIdleThreads`. A Claude instance's own idle
  compaction choice still wins over `idleCompaction`.
- A provider instance's fields override each other, so lock `providerInstances.<id>` as a whole,
  or pin single fields with [`providers.instances`](#providers). Lokal refuses a lock on one
  field inside an instance. A whole-instance lock covers only that instance; to cover every
  instance of a provider, use `providers.instances`.

## Limits

Leave a key out to keep Lokal's normal behavior.

### Permission modes

`maxRuntimeMode` is the broadest [permission mode](./permission-modes.md) any thread may use:
`approval-required` (Supervised), `auto-accept-edits`, `auto`, or `full-access`. It covers threads
that users start, agents start, and scheduled tasks start. A thread already above the limit cannot
run another turn until someone lowers its mode; its queued messages send once that happens. New
threads start at the limit when the user's default is above it.

With `maxRuntimeMode` set, you own each provider's launch settings: binary path, launch arguments,
config home, and the environment variables set on each provider. They come from
[`providers.instances`](#providers) or Lokal's defaults, and users cannot change them, because a
wrapper script, a launch flag, or a variable such as `NODE_OPTIONS` could otherwise turn off the
provider's approvals. Pin the variables your users need, such as a gateway URL, in
`providers.instances`.

Variables in the environment that starts Lokal itself still reach providers, and a default
binary path such as `claude` is looked up on that environment's `PATH`. A user could put their
own `claude` earlier on that `PATH`. Pin an absolute `binaryPath` in `providers.instances` for each
provider you allow.

ACP agents' own mode menus have no effect under `maxRuntimeMode`, except Antigravity's, whose modes
Lokal can place under the limit. Users still choose which ACP Registry agent runs; leave
`acpRegistry` out of `allowedDrivers` to stop that.

The limit decides which modes Lokal asks the provider for. It is not a sandbox; see
[What a policy does not cover](#what-a-policy-does-not-cover).

### Other limits

- `webhookTasks: false`: scheduled tasks and [workflows](./workflows.md) can't be started by webhook.
- `previewTunnel: false`: other devices can't open this machine's `localhost` pages.
- `clients`: leave it out, or make sure it lists `remote`. Without `remote` the server makes no pairing links,
  so no app can connect.

### Providers

`providers.allowedDrivers` lists the providers that may run, by ID: `codex` (Codex),
`claudeAgent` (Claude), `cursor` (Cursor), `grok` (Grok), `opencode` (OpenCode), `antigravity`
(Antigravity), `fx` (fx), `kiro` (Kiro), `pi` (Pi), `muse` (Muse Code), and `acpRegistry` (ACP
Registry).
`lokal policy check` rejects an ID this version does not know. Threads on other providers stay,
marked unavailable, and users can still turn those providers off.

`providers.instances` sets fields on every instance of a provider, such as an environment variable
that routes Claude through Amazon Bedrock or a base URL for a company gateway. `binaryPath` and
`launchArgs` work only for providers that have those settings. With `"locked": true`, users cannot
change the fields you set. With `"locked": false`, the fields fill in only what the user left
empty. A `codex` entry that is locked, or any `codex` entry under `maxRuntimeMode`, also rules out
[Connect with ChatGPT](./providers-codex.md#connect-with-chatgpt), since that runtime would skip
your fields. In the same way, an `opencode` entry like that rules out a server URL, so OpenCode
starts the binary you set.

## What a policy does not cover

The policy controls what Lokal does. Agents run through each provider's own program, which reads its own
configuration and which a user can also run outside Lokal. To restrict those programs, use their own managed
configuration, such as Claude Code's managed settings.

A user with administrator rights can edit or remove the policy. Lokal runs as the user, so a policy doesn't
stop someone who changes or replaces Lokal itself.
