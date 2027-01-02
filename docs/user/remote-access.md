# Remote access and pairing

Your agents run on one machine, the server. The desktop app and the phone app connect to it over
your own network. There is no account and no service in between: the server has to be on, and your
device has to be able to reach it.

## Choose how to connect

- **Tailscale** works from anywhere and needs no router changes. Install
  [Tailscale](https://tailscale.com/download) on the server and on each device, and sign in to the
  same tailnet. This is the easiest way.
- **A local network** works while both devices are on it. Give the server its LAN address.
- **The same machine** works with `127.0.0.1`, for example when the desktop app runs on the server.

The server listens on one address: your Tailscale IP, unless you chose another when you installed it.
Check or change it on the server:

```sh
lokal service status
lokal service set --host <ip> --port <port>
```

`set` restarts the server, which interrupts running agents. If the server doesn't come up on the new
address, it goes back to the old one. Devices you already paired need the new address; see
[Reach a server at more than one address](#reach-a-server-at-more-than-one-address).

The connection is plain HTTP, so keep it on a tailnet or a network you trust. Never forward the port to
the internet.

## Pair a device

On the server, run:

```sh
lokal pair
```

It prints a QR code, a pairing URL, an app link and a token. They hold the same code, which works once and
expires after five minutes. Run it again for every device.

- **Phone:** open the app, choose **Add environment** and scan the QR code, or enter the address and the
  code. Check the address, then connect.
- **Desktop app:** open the app link and press **Connect**, or paste the pairing URL under
  **Settings → Servers**.

A device stays paired while you keep using it. One you haven't used for 30 days has to pair again.

You can pair a device with several servers. Their projects and threads show in one list.

Treat a pairing URL as a password: don't post it in a screenshot, log or bug report.

## Use HTTPS

To reach the server over HTTPS through Tailscale:

```sh
lokal pair --tailscale
```

The link then uses an address such as `https://machine.tailnet.ts.net/`. Your tailnet needs MagicDNS
and HTTPS certificates; see
[Tailscale's guide](https://tailscale.com/docs/how-to/set-up-https-certificates). On Linux your user
also needs [permission to manage Tailscale](https://tailscale.com/docs/reference/troubleshooting/linux/linux-operator-permission).

The address stays available after a restart. To turn it off:

```sh
tailscale serve --https=443 --set-path=/ off
```

If another service already uses that port, add `--tailscale-serve-port <port>`.

## Reach a server at more than one address

A phone can keep several addresses for one server, such as its LAN address at home and its Tailscale
address elsewhere. Open the server under **Settings → Environments**, choose **Edit**, then **Add
route**, and enter a new address and code. The app uses the first route that answers, in the order you
give them.

If a route says **Sign-in refused**, pair that address again with **Add route**.

In the desktop app, pair the server again at its new address under **Settings → Servers**.

## Open a dev server's page

A `localhost` link in a thread means the server's machine, not yours. Lokal brings the page to you:

- **Desktop app:** click the link, or pick the dev server in **Thread details**. It opens in your own
  browser, with hot reload. The page stays open to your computer until you stop it or quit the app.
- **Phone:** long-press the link and choose **Open on this device**.

This works for web pages, not for databases or other services.

## Browser tabs on the server

Agents can use a browser that runs on the server. On the phone you can watch the tab an agent opened,
and choose **Take control** to type or click in it. Choose **Release control** when the agent should go
on.

The first tab downloads a headless Chrome of about 120 MB. Agents need permission to use it: turn on
**Agent browser access** under **Settings → Threads** on the phone.

### Browser host setup

Some Linux servers need one-time setup, because they block the browser's sandbox or lack libraries it
needs. The server says so when it starts, and shows the exact command for your installation:

```sh
sudo lokal browser setup
```

It is safe to run again. Without `sudo` it only reports what it would change.

## Link two servers

Link two machines, such as your desktop PC and a VPS, and agents on one can start and follow work on the
other. Linked environments is a beta feature.

1. On the phone, open **Settings → Labs** and turn on **Linked environments** for both machines.
2. On the machine you want to work on, run `lokal pair` to get a code.
3. On the machine you work from, run:

```sh
lokal environment link <address> --pairing-code <code> --access full-access
```

`--access` is the most that agents from this machine may do there, from `read-only` to `full-access`. A
link works one way; to let the other machine work back, link it in the other direction too.

You can also ask an agent, such as "delegate this to my vps". It shows a card where you check the
address, pick the access and enter the code.

`lokal environment list` shows your links, and `lokal environment unlink <id>` ends one. A link unused
for 30 days expires.

### Read a linked machine's threads

A thread that runs on a linked machine opens read-only on the phone. To reply, choose **Connect to
interact** and pair with that machine.

## See and remove devices

In the desktop app, **Settings → Paired devices** lists the devices that can control each server.
**Revoke** signs one out at once. On the server itself:

```sh
lokal auth session list
lokal auth session revoke <id>
```

Removing a server from the app only forgets it on that device. To end its access, revoke the device.

### Give a device fewer permissions

A paired device can do everything you can: run commands, change files and pair other devices. To make a
link that can do less, name the permissions it gets:

```sh
lokal pair --scope orchestration:read
```

Repeat `--scope` for each permission; `lokal pair --help` lists them. `terminal:operate` and
`orchestration:operate` both let a device run commands as your user, whatever else you leave out. To
change a device's permissions, pair it again with a new link.

## If you can't connect

1. On the server, run `lokal service status` and check that it is running and on the address you expect.
2. Check that the device can reach that address. With Tailscale, both devices must be connected.
3. Make a new code with `lokal pair`. Codes expire after five minutes and work once.
4. Read the server's log with `journalctl --user -u lokal -f` while you try again.
5. If the app says the versions don't match, [update](./updating.md#when-versions-dont-match) the side it
   names.

`lokal doctor` checks the installation and can repair common problems.
