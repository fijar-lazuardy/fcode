#!/usr/bin/env bash
# Builds the desktop client from this checkout and installs it for the current
# user, without root: the binary in ~/.local/share/fcode-desktop, its icon in
# the hicolor theme, and an applications-menu entry that handles fcode:// links.
# Rerun it after `git pull` to update.
#
#   desktop/scripts/install.sh [--skip-build]
#   desktop/scripts/install.sh --uninstall
#
# The command is `fcode-desktop`, not `fcode`: the server installer
# (packaging/install.sh) owns ~/.local/bin/fcode.
set -euo pipefail

desktop_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
app="fcode-desktop"
# The compositor matches a window to its entry by app id, and GTK takes that
# from the executable's name, so the entry and the icon are named `fcode`
# even though the command is `fcode-desktop`.
id="fcode"
app_dir="$HOME/.local/share/$app"
bin_dir="$HOME/.local/bin"
data_home="${XDG_DATA_HOME:-$HOME/.local/share}"
apps_dir="$data_home/applications"
icons_dir="$data_home/icons/hicolor"
entry="$apps_dir/$id.desktop"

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

if [ "$uninstall" = 1 ]; then
  rm -rf "$app_dir"
  rm -f "$bin_dir/$app" "$entry" "$apps_dir/$app.desktop"
  find "$icons_dir" \( -name "$id.png" -o -name "$app.png" \) -delete 2>/dev/null || true
  refresh_caches
  echo "Uninstalled $app. Its settings and paired servers are still in place."
  exit 0
fi

[ "$(uname -s)" = Linux ] || die "this script installs on Linux; on macOS copy build/darwin-universal/fcode.app to /Applications (see desktop/README.md)"
[ "$(id -u)" != 0 ] || die "run this as the user to install $app for, not as root"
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
[ -x "$out/fcode" ] || die "$out/fcode is missing; run without --skip-build"

# Entries earlier versions of this script wrote under the command's name.
rm -f "$apps_dir/$app.desktop"
find "$icons_dir" -name "$app.png" -delete 2>/dev/null || true

echo "==> Installing in $app_dir"
rm -rf "$app_dir"
mkdir -p "$app_dir" "$bin_dir" "$apps_dir"
cp "$out/fcode" "$app_dir/fcode"
chmod +x "$app_dir/fcode"
ln -sfn "$app_dir/fcode" "$bin_dir/$app"

for size in 512x512 256x256; do
  src="$out/fcode-$size.png"
  [ -f "$src" ] || src="$out/fcode.png"
  [ -f "$src" ] || continue
  mkdir -p "$icons_dir/$size/apps"
  cp "$src" "$icons_dir/$size/apps/$id.png"
done

cat >"$entry" <<EOF
[Desktop Entry]
Type=Application
Name=fcode
GenericName=Coding agent client
Comment=Native client for an fcode server
Exec=$app_dir/fcode %u
Icon=$id
Terminal=false
Categories=Development;
StartupWMClass=fcode
MimeType=x-scheme-handler/fcode;
EOF
command -v desktop-file-validate >/dev/null && desktop-file-validate "$entry"
refresh_caches
# So that `fcode pair`'s desktop link opens this build.
command -v xdg-mime >/dev/null && xdg-mime default "$id.desktop" x-scheme-handler/fcode 2>/dev/null || true

echo
echo "Installed fcode desktop. Open it from the applications menu, or run $bin_dir/$app"
case ":$PATH:" in
  *":$bin_dir:"*) ;;
  *) echo "($bin_dir is not on your PATH)" ;;
esac
echo "Pair it:   run 'fcode pair' on the server and open the desktop link it prints"
echo "Remove it: $0 --uninstall"
