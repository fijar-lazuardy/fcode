#!/usr/bin/env bash
# Builds this fcode checkout and installs it as a systemd user service.
# Rerun it after `git pull` to update: it rebuilds and restarts the service.
#
#   packaging/install.sh [--host <ip>] [--port <port>] [--skip-build]
#
# --host defaults to the host in an already-installed unit, else `tailscale ip -4`.
# --port defaults to the port in an already-installed unit, else 13780.
# FCODE_NODE overrides the node binary the service runs (default: fnm's default
# alias, else the node on PATH).
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
unit_dir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
unit="$unit_dir/fcode.service"
bin_dir="$HOME/.local/bin"

host=""
port=""
build=1
while [ $# -gt 0 ]; do
  case "$1" in
    --host) host="$2"; shift 2 ;;
    --port) port="$2"; shift 2 ;;
    --skip-build) build=0; shift ;;
    -h|--help) sed -n '2,10p' "$0"; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

die() { echo "error: $*" >&2; exit 1; }

if [ -f "$unit" ]; then
  [ -n "$host" ] || host="$(sed -n 's/^ExecStart=.*--host \([^ ]*\).*/\1/p' "$unit")"
  [ -n "$port" ] || port="$(sed -n 's/^ExecStart=.*--port \([^ ]*\).*/\1/p' "$unit")"
fi
if [ -z "$host" ]; then
  command -v tailscale >/dev/null || die "tailscale not found; pass --host <ip>"
  host="$(tailscale ip -4 | head -n1)"
  [ -n "$host" ] || die "tailscale has no IPv4 address; is it up? Or pass --host <ip>"
fi
port="${port:-13780}"

node="${FCODE_NODE:-}"
if [ -z "$node" ]; then
  fnm_default="${FNM_DIR:-$HOME/.local/share/fnm}/aliases/default/bin/node"
  if [ -x "$fnm_default" ]; then
    node="$fnm_default"
  else
    node="$(command -v node)" || die "node not found; install Node $(cat "$repo/.node-version") or set FCODE_NODE"
    node="$(readlink -f "$node")"
  fi
fi
want_major="$(cat "$repo/.node-version")"
have_major="$("$node" -p 'process.versions.node.split(".")[0]')"
[ "$have_major" = "$want_major" ] || die "$node is Node $have_major, fcode needs Node $want_major"

if [ "$build" = 1 ]; then
  # The build itself needs this node first on PATH, not whatever the shell has.
  export PATH="$(dirname "$node"):$PATH"
  if command -v vp >/dev/null; then
    vp="vp"
  elif [ -x "$repo/node_modules/.bin/vp" ]; then
    vp="$repo/node_modules/.bin/vp"
  else
    die "vp not found; install Vite+ (https://viteplus.dev/guide/)"
  fi
  echo "==> Installing dependencies"
  (cd "$repo" && "$vp" i)
  echo "==> Building the server"
  (cd "$repo" && "$vp" run --filter t3 build:bundle)
fi
[ -f "$repo/apps/server/dist/bin.mjs" ] || die "$repo/apps/server/dist/bin.mjs is missing; run without --skip-build"

echo "==> Linking $bin_dir/fcode"
mkdir -p "$bin_dir"
ln -sfn "$repo/apps/server/dist/bin.mjs" "$bin_dir/fcode"

echo "==> Writing $unit (host $host, port $port)"
mkdir -p "$unit_dir"
exec_start="ExecStart=$node $repo/apps/server/dist/bin.mjs serve --base-dir %h/.fcode --host $host --port $port"
sed "s|^ExecStart=.*|$exec_start|" "$repo/packaging/fcode.service" >"$unit"

if [ "$(loginctl show-user "$USER" -p Linger --value 2>/dev/null)" != "yes" ]; then
  echo "==> Enabling linger so fcode runs after logout and at boot"
  loginctl enable-linger "$USER"
fi

echo "==> Starting fcode"
systemctl --user daemon-reload
systemctl --user enable fcode >/dev/null
systemctl --user restart fcode
systemctl --user --no-pager status fcode | head -n 5 || true

echo
echo "fcode is running at http://$host:$port"
echo "Logs:            journalctl --user -u fcode -f"
echo "Pair a client:   fcode pair"
