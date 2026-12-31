#!/usr/bin/env bash
# Builds the desktop client from this checkout and installs it for the current
# user, without root: the binary in ~/.local/share/lokal-desktop, its icon in
# the hicolor theme, and an applications-menu entry that handles lokal:// and
# legacy fcode:// links. Rerun it after `git pull` to update.
#
#   desktop/scripts/install.sh [--skip-build]
#   desktop/scripts/install.sh --uninstall
#
# The command is `lokal-desktop`, not `lokal`: the server installer
# (packaging/install.sh) owns ~/.local/bin/lokal.
set -euo pipefail

desktop_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
app="lokal-desktop"
# The compositor matches a window to its entry by app id, and GTK takes that
# from the executable's name, so the entry and the icon are named `lokal`
# even though the command is `lokal-desktop`.
id="lokal"
old_app="fcode-desktop"
old_id="fcode"
app_dir="$HOME/.local/share/$app"
old_app_dir="$HOME/.local/share/$old_app"
bin_dir="$HOME/.local/bin"
data_home="${XDG_DATA_HOME:-$HOME/.local/share}"
apps_dir="$data_home/applications"
icons_dir="$data_home/icons/hicolor"
entry="$apps_dir/$id.desktop"
old_entry="$apps_dir/$old_id.desktop"

build=1
uninstall=0
while [ $# -gt 0 ]; do
  case "$1" in
    --skip-build) build=0; shift ;;
    --uninstall) uninstall=1; shift ;;
    -h|--help) sed -n '2,10p' "$0" | sed 's/^# \?//'; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

die() { echo "error: $*" >&2; exit 1; }

refresh_caches() {
  command -v update-desktop-database >/dev/null && update-desktop-database "$apps_dir" >/dev/null 2>&1 || true
  command -v gtk-update-icon-cache >/dev/null && gtk-update-icon-cache -tqf "$icons_dir" >/dev/null 2>&1 || true
}

escape_re() {
  printf '%s' "$1" | sed 's/[][\.^$*+?(){}|]/\\&/g'
}

entry_points_to() {
  local file="$1" dir="$2"
  [ -f "$file" ] && grep -qE "^Exec=\"?$(escape_re "$dir")/" "$file"
}

remove_old_install() {
  local old_link="$bin_dir/$old_app"
  local ours=0

  if [ -L "$old_link" ] && [ "$(readlink "$old_link")" = "$old_app_dir/fcode" ]; then
    rm -f "$old_link"
    ours=1
  fi
  for e in "$old_entry" "$apps_dir/$old_app.desktop"; do
    if entry_points_to "$e" "$old_app_dir"; then
      rm -f "$e"
      ours=1
    fi
  done
  if [ "$ours" = 1 ]; then
    find "$icons_dir" \( -name "$old_id.png" -o -name "$old_app.png" \) -delete 2>/dev/null || true
    rm -rf "$old_app_dir"
  fi
}

if [ "$uninstall" = 1 ]; then
  rm -rf "$app_dir"
  rm -f "$bin_dir/$app" "$entry" "$apps_dir/$app.desktop"
  find "$icons_dir" \( -name "$id.png" -o -name "$app.png" \) -delete 2>/dev/null || true
  refresh_caches
  echo "Uninstalled $app. Its settings and paired servers are still in place."
  exit 0
fi

[ "$(uname -s)" = Linux ] || die "this script installs on Linux; on macOS copy build/darwin-universal/lokal.app to /Applications (see desktop/README.md)"
[ "$(id -u)" != 0 ] || die "run this as the user to install $app for, not as root"
case "$app_dir" in
  *[\"\$\`\\%]*) die "cannot install in $app_dir: a desktop entry cannot hold that path" ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "no build for $(uname -m)" ;;
esac
out="$desktop_dir/build/linux-$arch"

if [ "$build" = 1 ]; then
  command -v go >/dev/null || die "go not found; install Go 1.27+ (with mise: eval \"\$(mise env)\")"
  echo "==> Building the desktop client for linux/$arch"
  (cd "$desktop_dir" && go tool mygo build -platform "linux/$arch" -skip-dmg)
fi
[ -x "$out/lokal" ] || die "$out/lokal is missing; run without --skip-build"

echo "==> Installing in $app_dir"
mkdir -p "$HOME/.local/share" "$bin_dir" "$apps_dir"
staging="$(mktemp -d "$HOME/.local/share/.lokal-desktop.XXXXXX")"
trap 'rm -rf "$staging"' EXIT
cp "$out/lokal" "$staging/lokal"
chmod +x "$staging/lokal"
chmod 755 "$staging"
rm -rf "$app_dir"
mv "$staging" "$app_dir"
trap - EXIT
ln -sfn "$app_dir/lokal" "$bin_dir/$app"

for size in 512x512 256x256; do
  src="$out/lokal-$size.png"
  [ -f "$src" ] || src="$out/lokal.png"
  [ -f "$src" ] || continue
  mkdir -p "$icons_dir/$size/apps"
  cp "$src" "$icons_dir/$size/apps/$id.png"
done

cat >"$entry" <<EOF
[Desktop Entry]
Type=Application
Name=Lokal
GenericName=Coding agent client
Comment=Native client for a Lokal server
Exec="$app_dir/lokal" %u
Icon=$id
Terminal=false
Categories=Development;
StartupWMClass=lokal
MimeType=x-scheme-handler/lokal;x-scheme-handler/fcode;
EOF
command -v desktop-file-validate >/dev/null && desktop-file-validate "$entry"
# Only after the new install succeeds, remove an old fcode-desktop install if
# this script created it. Never touch ~/.config/fcode or fcode-desktop-previous.
remove_old_install
refresh_caches
# So that `lokal pair`'s desktop link (and legacy fcode:// links) open this build.
command -v xdg-mime >/dev/null && xdg-mime default "$id.desktop" x-scheme-handler/lokal 2>/dev/null || true
command -v xdg-mime >/dev/null && xdg-mime default "$id.desktop" x-scheme-handler/fcode 2>/dev/null || true

echo
echo "Installed Lokal desktop. Open it from the applications menu, or run $bin_dir/$app"
case ":$PATH:" in
  *":$bin_dir:"*) ;;
  *) echo "($bin_dir is not on your PATH)" ;;
esac
echo "Pair it:   run 'lokal pair' on the server and open the desktop link it prints"
echo "Remove it: $0 --uninstall"
