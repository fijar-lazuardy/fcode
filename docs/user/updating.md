# Updating Lokal

The server and the apps are updated separately. Update the server first, then the apps.

## Before you update

Updating the server restarts it, which interrupts running agents and terminal commands. Threads,
settings and project files stay. With **Continue after restart** on, which is the default, supported
threads pick up where they were. You find it on the phone under **Settings → Maintenance**. A thread
that waits for your answer or approval keeps waiting.

## Update the server

Run the installer again on the server's machine. For a server built from source:

```sh
cd ~/lokal
git pull
packaging/install.sh
```

Once releases are published, this updates a server installed from a release:

```sh
curl -fsSL https://github.com/fijar-lazuardy/lokal/releases/latest/download/install.sh | bash
```

Both keep the address and your data, and go back to the previous version if the new one doesn't start.
The apps can't update the server for you.

## Update the desktop app

From source, run `desktop/scripts/install.sh` again after `git pull`. Once releases are published:

```sh
curl -fsSL https://github.com/fijar-lazuardy/lokal/releases/latest/download/install.sh | bash -s -- desktop
```

On macOS, download the new version and replace the app in `/Applications`.

## Update the phone app

Build and install the new version with `scripts/build-apk.sh --install`. Your paired servers stay.

## When versions don't match

If an app and a server are too far apart to work together, the connection is refused with a message
that says which one to update. Update that side, then reconnect.

## If the server doesn't start

1. Run `lokal service status`, and read the log with `journalctl --user -u lokal -e`.
2. Run `lokal doctor` to find and repair common problems.
3. Run the installer again.

Only one server can use a data folder at a time. If the log says another server owns it, stop that one
first.

If you can't find the cause, [let an agent triage it](./triage.md).

## Update provider CLIs

**Settings → Maintenance** in the desktop app lists the provider CLIs on each server. **Update**
installs the newest version once that provider's running work is done. When the server can't do that
itself, you see the command to run on it. On the phone, open the server under **Settings →
Environments**.

Threads that are already running keep the old version until their session ends.

New models may only show after an update check. If a new model is missing, turn on **Check provider
updates** under **Settings → Maintenance** on the phone, then refresh the provider.

## Moving from fcode

Lokal was called fcode before. To move an existing installation:

- **Server:** run `packaging/install.sh`. It stops `fcode.service`, moves `~/.fcode` to `~/.lokal`,
  leaves a link at the old place, and starts `lokal.service`. If anything fails, it puts the old service
  and folder back. If both folders already exist, it stops and asks you to sort that out first. The
  `fcode` command keeps working as another name for `lokal`.
- **Desktop app:** close the old app, then install and start Lokal. The first start copies your settings,
  drafts and paired servers and leaves the old files alone.
- **Phone:** Lokal is a new app there. Install it, pair it with `lokal pair`, and remove the old one.

Old `fcode://` links still open.
