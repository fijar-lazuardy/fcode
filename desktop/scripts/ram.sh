#!/usr/bin/env bash
# Records the desktop client's private memory while idle, on a long thread and
# while a reply streams, against the 50 MB target. RSS is the wrong number on
# Linux: most of it is GPU driver code shared with every other GL process.
#
#   scripts/ram.sh                 # launch the build in ./build and measure it
#   scripts/ram.sh -p <pid>        # measure a client that is already running
#   SECONDS_PER_PHASE=30 scripts/ram.sh
#
# The client must already be paired with a server that has a long thread.
set -euo pipefail

target_mb=50
seconds=${SECONDS_PER_PHASE:-20}
cd "$(dirname "$0")/.."

pid=""
if [[ ${1:-} == "-p" ]]; then
	pid=${2:?usage: scripts/ram.sh [-p pid | binary]}
else
	case "$(uname -s)" in
	Linux) bin=${1:-build/linux-amd64/fcode} ;;
	Darwin) bin=${1:-build/darwin-universal/fcode.app/Contents/MacOS/fcode} ;;
	*) echo "unsupported OS" >&2 && exit 1 ;;
	esac
	[[ -x $bin ]] || { echo "no build at $bin; run: go tool mygo build" >&2 && exit 1; }
	"$bin" >/dev/null 2>&1 &
	pid=$!
	trap 'kill "$pid" 2>/dev/null || true' EXIT
fi

# Private memory of $pid in KiB.
private_kb() {
	if [[ -r /proc/$pid/smaps_rollup ]]; then
		awk '/^Private_(Clean|Dirty):/ { kb += $2 } END { print kb }' "/proc/$pid/smaps_rollup"
	else
		# macOS: phys_footprint is what Activity Monitor calls Memory.
		footprint -p "$pid" 2>/dev/null | awk '
			/phys_footprint:/ {
				v = $2; u = $3
				if (u ~ /^G/) v *= 1048576; else if (u ~ /^M/) v *= 1024; else if (u ~ /^B/) v /= 1024
				print int(v); exit
			}'
	fi
}

# Samples for $seconds and prints "median max" in MB.
sample() {
	local samples=()
	local end=$((SECONDS + seconds))
	while ((SECONDS < end)); do
		kill -0 "$pid" 2>/dev/null || { echo "client exited" >&2 && exit 1; }
		samples+=("$(private_kb)")
		sleep 0.5
	done
	printf '%s\n' "${samples[@]}" | sort -n | awk '
		{ v[NR] = $1 }
		END { printf "%.1f %.1f\n", v[int((NR + 1) / 2)] / 1024, v[NR] / 1024 }'
}

phases=(
	"idle|Leave the client connected on an empty new-thread page."
	"long thread|Open your longest thread and scroll to the bottom."
	"streaming|Send a prompt that gets a long reply; press Enter as it starts streaming."
)

results=()
for phase in "${phases[@]}"; do
	name=${phase%%|*}
	echo
	echo "== $name: ${phase#*|}"
	read -r -p "   Press Enter when ready (samples for ${seconds}s)... "
	read -r median max < <(sample)
	results+=("$name|$median|$max")
done

echo
printf '%-12s %10s %10s  %s\n' phase median_MB max_MB "target ${target_mb} MB"
fail=0
for r in "${results[@]}"; do
	IFS='|' read -r name median max <<<"$r"
	verdict=ok
	if awk -v m="$max" -v t="$target_mb" 'BEGIN { exit !(m > t) }'; then
		verdict=OVER
		fail=1
	fi
	printf '%-12s %10s %10s  %s\n' "$name" "$median" "$max" "$verdict"
done
exit "$fail"
