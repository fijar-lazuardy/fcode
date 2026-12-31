#!/bin/sh
# Installs Lokal from its GitHub releases, for the current user and without root.
# Published as the release's install.sh.
#
#   curl -fsSL <url>/install.sh | bash                            server
#   curl -fsSL <url>/install.sh | bash -s -- --host X --port N    server, on X:N
#   curl -fsSL <url>/install.sh | bash -s -- desktop              desktop client
#   ... | bash -s -- --uninstall | desktop --uninstall
#
# Options: --host <address>, --port <port>, --version <tag>, --yes (restart without asking),
# --uninstall. Rerun it to update. LOKAL_INSTALL_DIR moves the server files
# (default ~/.local/share/lokal); LOKAL_RELEASE_BASE_URL replaces the releases URL.
set -eu

# The release workflow replaces this with its tag.
release_tag='__LOKAL_RELEASE_TAG__'
releases='https://github.com/fijar-lazuardy/lokal/releases'

die() {
	echo "error: $*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
Usage: install.sh [desktop] [--host <address>] [--port <port>] [--version <tag>] [--yes]
       install.sh [desktop] --uninstall
EOF
}

# download <url> <file>
download() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		die "curl or wget is needed"
	fi
}

# The tag the releases/latest page redirects to.
latest_tag() {
	if command -v curl >/dev/null 2>&1; then
		url=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$releases/latest") || url=
	elif command -v wget >/dev/null 2>&1; then
		url=$(wget -S --spider "$releases/latest" 2>&1 |
			tr -d '\r' | sed -n 's/^ *[Ll][Oo][Cc][Aa][Tt][Ii][Oo][Nn]: *\([^ ]*\).*/\1/p' |
			tail -n 1) || url=
	else
		die "curl or wget is needed"
	fi
	case "$url" in
	*/tag/?*) printf '%s\n' "${url##*/tag/}" ;;
	*) die "could not find the latest release at $releases/latest; pass --version <tag>" ;;
	esac
}

# fetch_asset <name>: into $work, checked against the release's SHA256SUMS.
fetch_asset() {
	echo "Downloading $1 ($tag)"
	download "$releases/download/$tag/$1" "$work/$1" || die "could not download $1 from release $tag"
	download "$releases/download/$tag/SHA256SUMS" "$work/SHA256SUMS" ||
		die "could not download SHA256SUMS from release $tag"
	expected=$(awk -v name="$1" '$2 == name || $2 == "*" name { print $1; exit }' "$work/SHA256SUMS")
	[ -n "$expected" ] || die "SHA256SUMS of release $tag does not list $1"
	if command -v sha256sum >/dev/null 2>&1; then
		actual=$(sha256sum "$work/$1")
	else
		actual=$(shasum -a 256 "$work/$1")
	fi
	[ "${actual%% *}" = "$expected" ] || die "checksum mismatch for $1; nothing was installed"
}

# unpack <archive> <dir>
unpack() {
	tar -tzf "$1" >"$work/names" || die "$1 is not a .tar.gz archive"
	if grep -Eq '^/|(^|/)\.\.(/|$)' "$work/names"; then
		die "$1 holds paths outside itself"
	fi
	tar -xzf "$1" -C "$2"
}

# Restarting the service ends everything in it (lokal.service or legacy fcode.service), and in its agents' scopes.
inside_service() {
	grep -Eq '/(lokal|fcode)\.service(/|$)|/app-t3code-agents[^/]*\.slice/' /proc/self/cgroup 2>/dev/null
}

# Runs a command with the terminal on stdin, which under `curl | bash` is the script.
with_terminal() {
	if (: </dev/tty) 2>/dev/null; then
		"$@" </dev/tty
	else
		"$@" </dev/null
	fi
}

check_path() {
	case ":$PATH:" in
	*":$bin_dir:"*) ;;
	*) echo "Note: $bin_dir is not on your PATH. Add it, or run $bin_dir/$1 by its full path." ;;
	esac
}

install_server() {
	fetch_asset "lokal-server-linux-$arch.tar.gz"
	mkdir -p "$root/versions"
	staging=$(mktemp -d "$root/.staging.XXXXXX")
	unpack "$work/lokal-server-linux-$arch.tar.gz" "$staging"
	content=$staging
	if [ ! -e "$content/lokal" ]; then
		for entry in "$staging"/*; do content=$entry; done
	fi
	[ -x "$content/lokal" ] || die "the archive holds no lokal executable"
	output=$("$content/lokal" --version </dev/null) || die "the downloaded lokal does not run here"
	version=${output##* }
	version=${version#v}
	case "$version" in
	'' | .* | *[!A-Za-z0-9.+-]*) die "unexpected version output: $output" ;;
	esac

	# A new directory each time: the version in use stays as it is.
	destination=$root/versions/$version
	if [ -e "$destination" ]; then destination=$destination.$$; fi
	pending=$destination
	mv "$content" "$destination"

	# The new lokal switches `current` and the links itself (including temporary `fcode` alias),
	# takes over any legacy fcode.service, and switches back if its server does not come up.
	# From inside the service it finishes after this script has.
	with_terminal "$destination/lokal" service install --activate "$@" ||
		die "Lokal $version was not set up"
	pending=

	echo
	check_path lokal
	echo "Pair a client with: lokal pair"
}

# Removes an unpacked version that did not become the current one.
discard_pending() {
	[ -n "$pending" ] || return 0
	[ "$(readlink "$root/current" 2>/dev/null)" = "versions/${pending##*/}" ] || rm -rf "$pending"
}

uninstall_server() {
	[ -e "$root/current/lokal" ] || die "no Lokal server installed by this script in $root"
	if inside_service; then
		die "run this from a terminal outside Lokal: it stops the server it is running in"
	fi
	# A unit that runs another build, such as one from source, stays.
	with_terminal "$root/current/lokal" service uninstall --only-under "$root" "$@" ||
		die "nothing was removed"
	real_root=$(cd "$root" && pwd -P)
	# Also remove the temporary `fcode` alias if it points into this install.
	for name in lokal fcode; do
		link=$bin_dir/$name
		if [ -L "$link" ]; then
			# Resolved, since HOME or the install directory may be behind a link.
			case "$(readlink -f "$link")" in
			"$real_root"/*) rm -f "$link" ;;
			esac
		fi
	done
	rm -rf "$root/versions" "$root/current" "$root"/.staging.*
	rmdir "$root" 2>/dev/null || true
	echo "Uninstalled the Lokal server. Its data in ~/.lokal is still there."
}

data_dirs() {
	app_dir=$HOME/.local/share/lokal-desktop
	data_home=${XDG_DATA_HOME:-$HOME/.local/share}
	# The window's app id is the executable's name, so the entry and icon are `lokal`.
	entry=$data_home/applications/lokal.desktop
	icon=$data_home/icons/hicolor/512x512/apps/lokal.png
}

refresh_caches() {
	if command -v update-desktop-database >/dev/null 2>&1; then
		update-desktop-database "$data_home/applications" >/dev/null 2>&1 || true
	fi
	if command -v gtk-update-icon-cache >/dev/null 2>&1; then
		gtk-update-icon-cache -tqf "$data_home/icons/hicolor" >/dev/null 2>&1 || true
	fi
}

install_desktop() {
	data_dirs
	case "$app_dir" in
	*[\"\$\`\\%]*) die "cannot install in $app_dir: a desktop entry cannot hold that path" ;;
	esac
	fetch_asset "lokal-desktop-linux-$arch.tar.gz"
	mkdir -p "$HOME/.local/share"
	staging=$(mktemp -d "$HOME/.local/share/.lokal-desktop.XXXXXX")
	unpack "$work/lokal-desktop-linux-$arch.tar.gz" "$staging"
	[ -x "$staging/lokal" ] || die "the archive holds no lokal executable"
	chmod 755 "$staging"
	rm -rf "$app_dir"
	mv "$staging" "$app_dir"

	mkdir -p "$bin_dir" "$data_home/applications" "$(dirname "$icon")"
	# `lokal` in ~/.local/bin is the server's.
	ln -sfn "$app_dir/lokal" "$bin_dir/lokal-desktop"
	[ ! -f "$app_dir/lokal.png" ] || cp "$app_dir/lokal.png" "$icon"
	cat >"$entry" <<EOF
[Desktop Entry]
Type=Application
Name=Lokal
GenericName=Coding agent client
Comment=Native client for a Lokal server
Exec="$app_dir/lokal" %u
Icon=lokal
Terminal=false
Categories=Development;
StartupWMClass=lokal
MimeType=x-scheme-handler/lokal;x-scheme-handler/fcode;
EOF
	refresh_caches
	if command -v xdg-mime >/dev/null 2>&1; then
		xdg-mime default lokal.desktop x-scheme-handler/lokal 2>/dev/null || true
		xdg-mime default lokal.desktop x-scheme-handler/fcode 2>/dev/null || true
	fi

	echo "Installed Lokal desktop. Open it from the applications menu, or run lokal-desktop."
	if command -v ldd >/dev/null 2>&1; then
		missing=$(ldd "$app_dir/lokal" 2>/dev/null | awk '/not found/ { print $1 }')
		if [ -n "$missing" ]; then
			echo "It needs libraries that are not installed:" >&2
			echo "$missing" >&2
		fi
	fi
	echo "It needs GTK 4.14 or later."
	check_path lokal-desktop
}

uninstall_desktop() {
	data_dirs
	[ -d "$app_dir" ] || die "Lokal desktop is not installed in $app_dir"
	link=$bin_dir/lokal-desktop
	if [ -L "$link" ] && [ "$(readlink "$link")" = "$app_dir/lokal" ]; then
		rm -f "$link"
	fi
	if [ -f "$entry" ] && grep -qF "$app_dir/" "$entry"; then
		rm -f "$entry" "$icon"
	fi
	rm -rf "$app_dir"
	refresh_caches
	echo "Uninstalled Lokal desktop. Its settings and paired servers are still there."
}

main() {
	target=server
	uninstall=0
	host=
	port=
	tag=
	yes=0
	while [ $# -gt 0 ]; do
		case "$1" in
		desktop) target=desktop ;;
		--uninstall) uninstall=1 ;;
		--yes) yes=1 ;;
		--host | --port | --version)
			[ $# -gt 1 ] || die "$1 needs a value"
			case "$1" in
			--host) host=$2 ;;
			--port) port=$2 ;;
			--version) tag=$2 ;;
			esac
			shift
			;;
		-h | --help)
			usage
			return
			;;
		*)
			usage >&2
			exit 2
			;;
		esac
		shift
	done

	case "$(uname -s)" in
	Linux) ;;
	Darwin) die "on macOS, download the .zip of Lokal desktop from $releases/latest" ;;
	*) die "this script installs on Linux only; see $releases/latest" ;;
	esac
	[ "$(id -u)" != 0 ] || die "run this as the user who will use Lokal, not as root"
	[ -n "${HOME:-}" ] || die "HOME is not set"
	bin_dir=$HOME/.local/bin
	root=${LOKAL_INSTALL_DIR:-$HOME/.local/share/lokal}
	while [ "${root%/}" != "$root" ]; do root=${root%/}; done
	case "$root" in
	/*) ;;
	*) die "LOKAL_INSTALL_DIR must be an absolute path below /" ;;
	esac
	releases=${LOKAL_RELEASE_BASE_URL:-$releases}
	releases=${releases%/}

	if [ "$uninstall" = 1 ]; then
		if [ "$target" = desktop ]; then
			uninstall_desktop
		elif [ "$yes" = 1 ]; then
			uninstall_server --yes
		else
			uninstall_server
		fi
		return
	fi

	case "$(uname -m)" in
	x86_64 | amd64) arch=x64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) die "Lokal has no build for $(uname -m)" ;;
	esac
	for loader in /lib/ld-musl-*; do
		# Some glibc systems carry the musl loader too, so ask libc as well.
		if [ -e "$loader" ] && ! getconf GNU_LIBC_VERSION >/dev/null 2>&1; then
			die "Lokal needs glibc; this system uses musl (such as Alpine)"
		fi
	done

	if [ -z "$tag" ]; then
		case "$release_tag" in
		__*) tag=$(latest_tag) ;;
		*) tag=$release_tag ;;
		esac
	fi
	case "$tag" in
	[0-9]*) tag=v$tag ;;
	esac
	case "$tag" in
	*[!A-Za-z0-9.+_-]*) die "invalid version: $tag" ;;
	esac

	work=$(mktemp -d)
	staging=
	pending=
	trap 'rm -rf "$work" ${staging:+"$staging"}; discard_pending' EXIT
	trap 'exit 1' HUP INT TERM

	if [ "$target" = desktop ]; then
		[ -z "$host$port" ] || die "--host and --port are for the server"
		install_desktop
		return
	fi
	set --
	[ -z "$host" ] || set -- "$@" --host "$host"
	[ -z "$port" ] || set -- "$@" --port "$port"
	[ "$yes" = 0 ] || set -- "$@" --yes
	install_server "$@"
}

main "$@"
