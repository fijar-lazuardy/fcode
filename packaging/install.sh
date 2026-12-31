#!/usr/bin/env bash
# Builds this Lokal checkout and installs it as a systemd user service.
# Rerun it after `git pull` to update: it rebuilds and restarts the service.
#
#   packaging/install.sh [--host <ip>] [--port <port>] [--skip-build]
#
# --host defaults to the host in an already-installed unit, else this machine's
# Tailscale IP, else it asks (Enter: 127.0.0.1).
# --port defaults to the port in an already-installed unit, else 13780.
# LOKAL_NODE overrides the node binary the service runs (default: fnm's default
# alias, else the node on PATH).
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
bin_dir="$HOME/.local/bin"

host=""
port=""
build=1
while [ $# -gt 0 ]; do
  case "$1" in
    --host|--port)
      [ $# -gt 1 ] || { echo "error: $1 needs a value" >&2; exit 2; }
      if [ "$1" = --host ]; then host="$2"; else port="$2"; fi
      shift 2 ;;
    --skip-build) build=0; shift ;;
    -h|--help) sed -n '2,11p' "$0"; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

die() { echo "error: $*" >&2; exit 1; }

node="${LOKAL_NODE:-}"
if [ -z "$node" ]; then
  fnm_default="${FNM_DIR:-$HOME/.local/share/fnm}/aliases/default/bin/node"
  if [ -x "$fnm_default" ]; then
    node="$fnm_default"
  else
    node="$(command -v node)" || die "node not found; install Node $(cat "$repo/.node-version") or set LOKAL_NODE"
    node="$(readlink -f "$node")"
  fi
fi
want_major="$(cat "$repo/.node-version")"
have_major="$("$node" -p 'process.versions.node.split(".")[0]')"
[ "$have_major" = "$want_major" ] || die "$node is Node $have_major, Lokal needs Node $want_major"

if [ "$build" = 1 ]; then
  # The build itself needs this node first on PATH, not whatever the shell has.
  PATH="$(dirname "$node"):$PATH"
  export PATH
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

# Host choice, the unit, linger, legacy fcode.service takeover and the restart
# live in the CLI. It keeps an installed unit's address and other settings
# unless a flag changes them.
args=(--node "$node" --yes)
[ -z "$host" ] || args+=(--host "$host")
[ -z "$port" ] || args+=(--port "$port")
"$node" "$repo/apps/server/dist/bin.mjs" service install "${args[@]}"

# Last, so a refused or failed install leaves the commands on the previous checkout.
echo "==> Linking $bin_dir/lokal"
mkdir -p "$bin_dir"
ln -sfn "$repo/apps/server/dist/bin.mjs" "$bin_dir/lokal"
# Temporary alias while scripts and users transition from `fcode`.
ln -sfn "$repo/apps/server/dist/bin.mjs" "$bin_dir/fcode"
