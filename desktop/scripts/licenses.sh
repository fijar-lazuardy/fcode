#!/usr/bin/env bash
# Copies the licenses of what the client ships into internal/app/licenses,
# which Settings → About shows. Rerun it after changing go.mod; a test fails
# until it was.
set -euo pipefail
cd "$(dirname "$0")/.."
out=internal/app/licenses
rm -f "$out"/*.txt

add() { # name, file
	cp "$2" "$out/$(tr '/ ' '__' <<<"$1").txt"
	chmod 644 "$out/$(tr '/ ' '__' <<<"$1").txt"
}

add lokal ../LICENSE
add Go "$(go env GOROOT)/LICENSE"
while read -r module dir; do
	license=$(find "$dir" -maxdepth 1 -iname 'LICENSE*' | sort | head -1)
	[ -n "$license" ] || { echo "no license in $module" >&2 && exit 1; }
	add "$module" "$license"
done < <(go list -deps -f '{{with .Module}}{{if .Version}}{{.Path}} {{.Dir}}{{end}}{{end}}' . | sort -u)

# Code of others within those modules.
dir() { go list -m -f '{{.Dir}}' "$1"; }
add "HarfBuzz" "$(dir github.com/go-text/typesetting)/harfbuzz/LICENSE"
add "MyGo shader compiler" "$(dir github.com/egoist/mygo)/internal/shader/LICENSE"
goja=$(dir github.com/dop251/goja)/ftoa
cat "$goja/LICENSE_LUCENE" "$goja/internal/fast/LICENSE_V8" >>"$out/github.com_dop251_goja.txt"
add "Pele diagram renderer" scripts/pele-license.txt # written by mermaid.sh
add "MathJax" scripts/mathjax-license.txt # written by mathjax.sh
add "PDFium" scripts/pdfium-license.txt
add "Host Grotesk" scripts/host-grotesk-license.txt
add "Geist Mono" scripts/geist-mono-license.txt

cat >"$out/Lucide_icons.txt" <<'TEXT'
ISC License

Copyright (c) for portions of Lucide are held by Cole Bemis 2013-2022 as part of Feather (MIT). All other copyright (c) for Lucide are held by Lucide Contributors 2022.

Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted, provided that the above copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
TEXT
ls "$out"
