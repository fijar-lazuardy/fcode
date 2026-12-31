#!/usr/bin/env bash
# Writes the app's icon PNGs from fc-mark.svg. Needs rsvg-convert and ImageMagick.
set -euo pipefail
cd "$(dirname "$0")"

paths=$(grep '<path' fc-mark.svg)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# png <name> <pixels> <letter width as a share of the canvas> [backdrop svg]
png() {
  local scale
  scale=$(awk -v share="$3" 'BEGIN { printf "%.5f", share * 1024 / 454 }')
  printf '<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">%s<g transform="translate(512 512) scale(%s) translate(-512 -512)">%s</g></svg>' \
    "${4-}" "$scale" "$paths" >"$work/$1.svg"
  rsvg-convert -w "$2" -h "$2" "$work/$1.svg" -o "$work/$1.png"
  magick "$work/$1.png" -strip "../$1.png"
}

# The production, preview and development apps differ by background. app.config.ts repeats these.
for variant in prod:#000000 preview:#5b48b8 dev:#1f6feb; do
  name=${variant%%:*}
  color=${variant#*:}
  square="<rect width=\"1024\" height=\"1024\" fill=\"$color\"/>"
  # Store and launcher icon: full bleed and opaque.
  png "icon-$name" 1024 0.56 "$square"
  magick "../icon-$name.png" -background "$color" -alpha remove -alpha off "../icon-$name.png"
  # iOS splash: the system draws it as is, so it carries its own corners.
  png "splash-icon-$name" 1024 0.56 "<rect width=\"1024\" height=\"1024\" rx=\"230\" fill=\"$color\"/>"
  # Android 12+ masks the splash to the central two thirds.
  png "android-splash-icon-$name" 1152 0.46 "$square"
done

# Launcher masks may cut everything outside the central 61%.
png android-icon-foreground 432 0.42
png android-notification-icon 96 0.92
