#!/usr/bin/env bash
# Bundles pele, the Mermaid renderer the mobile app uses, into
# internal/app/mermaid.js.gz, which the client runs in a Go JavaScript engine.
# Rerun it, and licenses.sh, after the mobile app moves to another pele.
#
#   scripts/mermaid.sh [checkout with node_modules]
set -euo pipefail
root=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
cd "$(dirname "$0")/.."
pele=$root/apps/mobile/node_modules/pele
esbuild=$(find "$root/node_modules/.pnpm" -path '*/esbuild@*/node_modules/esbuild/bin/esbuild' | sort -V | tail -1)
[ -f "$pele/dist/pele.js" ] && [ -n "$esbuild" ] || { echo "no pele or esbuild in $root; install its packages first" >&2 && exit 1; }

# es2020 is what the Go engine understands.
echo "export { render } from '$pele/dist/pele.js'" |
	"$esbuild" --bundle --minify --charset=utf8 --format=iife --global-name=pele --target=es2020 --log-level=warning |
	gzip -9 -n >internal/app/mermaid.js.gz
{
	echo "pele $(sed -n 's/.*"version": "\(.*\)".*/\1/p' "$pele/package.json") (https://pele.run)"
	echo
	cat "$pele/LICENSE"
} >scripts/pele-license.txt
ls -l internal/app/mermaid.js.gz
