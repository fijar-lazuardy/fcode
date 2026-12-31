#!/usr/bin/env bash
# Writes the app's icon PNGs from lokal-mark.svg. Needs rsvg-convert and ImageMagick.
set -euo pipefail
cd "$(dirname "$0")"

# lokal-mark.svg uses viewBox "0 -9 512 512"; its painted symbol (including the 68px roof stroke)
# spans x=[42,470] (width 428) and y=[42,452] (height 410), centred at (256, 247).
paths=$(tr '\n' ' ' < lokal-mark.svg | sed -E 's/.*<svg[^>]*>(.*)<\/svg>.*/\1/')
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# png <name> <pixels> <symbol width as a share of the canvas> <foreground color> [backdrop svg]
png() {
  local scale coloured
  scale=$(awk -v share="$3" 'BEGIN { printf "%.5f", share * 1024 / 428 }')
  coloured=${paths//currentColor/$4}
  printf '<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">%s<g fill="%s" color="%s" transform="translate(512 512) scale(%s) translate(-256 -247)">%s</g></svg>' \
    "${5-}" "$4" "$4" "$scale" "$coloured" >"$work/$1.svg"
  rsvg-convert -w "$2" -h "$2" "$work/$1.svg" -o "$work/$1.png"
  magick "$work/$1.png" -strip "../$1.png"
}

# The production, preview and development apps differ by background. app.config.ts repeats these.
for variant in prod:#111111 preview:#5b48b8 dev:#1f6feb; do
  name=${variant%%:*}
  color=${variant#*:}
  square="<rect width=\"1024\" height=\"1024\" fill=\"$color\"/>"
  # Store and launcher icon: full bleed and opaque.
  png "icon-$name" 1024 0.62 '#f5f5f5' "$square"
  magick "../icon-$name.png" -background "$color" -alpha remove -alpha off "../icon-$name.png"
  # iOS splash: the system draws it as is, so it carries its own corners.
  png "splash-icon-$name" 1024 0.62 '#f5f5f5' "<rect width=\"1024\" height=\"1024\" rx=\"230\" fill=\"$color\"/>"
  # Android 12+ masks the splash to the central two thirds.
  png "android-splash-icon-$name" 1152 0.48 '#f5f5f5' "$square"
done

# Launcher masks may cut everything outside the central 61%.
png android-icon-foreground 432 0.44 '#ffffff'
png android-notification-icon 96 0.90 '#ffffff'
