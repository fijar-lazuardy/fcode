#!/usr/bin/env bash
# Bundles MathJax into internal/app/mathjax.js.gz, which the client runs in a Go
# JavaScript engine to draw TeX. Rerun it, and licenses.sh, to move to another
# MathJax.
#
#   scripts/mathjax.sh [checkout with node_modules]
set -euo pipefail
version=3.2.2
integrity=sha512-+LfG9Fik+OuI8SLwsiR02IVdjcnRCy5MufYLi0C3TdMT56L/pjB0alMVGgoWJF8pN9Rc7FESycZB9BMNWIid5w==
root=$(cd "${1:-$(dirname "$0")/../..}" && pwd)
cd "$(dirname "$0")/.."
esbuild=$(find "$root/node_modules/.pnpm" -path '*/esbuild@*/node_modules/esbuild/bin/esbuild' | sort -V | tail -1)
[ -n "$esbuild" ] || { echo "no esbuild in $root; install its packages first" >&2 && exit 1; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
npm pack --silent --pack-destination "$tmp" "mathjax-full@$version" >/dev/null
tarball=$tmp/mathjax-full-$version.tgz
[ "sha512-$(openssl dgst -sha512 -binary "$tarball" | base64 -w0)" = "$integrity" ] ||
	{ echo "mathjax-full $version is not the expected archive" >&2 && exit 1; }
mkdir -p "$tmp/node_modules/mathjax-full"
tar -xzf "$tarball" -C "$tmp/node_modules/mathjax-full" --strip-components=1

# es2020 is what the Go engine understands.
NODE_PATH=$tmp/node_modules "$esbuild" scripts/mathjax-entry.js --bundle --minify --charset=utf8 \
	--format=iife --global-name=lokalMath --target=es2020 --log-level=warning \
	--define:PACKAGE_VERSION="\"$version\"" |
	gzip -9 -n >internal/app/mathjax.js.gz
{
	echo "mathjax-full $version (https://www.mathjax.org)"
	echo
	cat "$tmp/node_modules/mathjax-full/LICENSE"
} >scripts/mathjax-license.txt
ls -l internal/app/mathjax.js.gz
