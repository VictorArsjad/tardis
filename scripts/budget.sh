#!/bin/sh
# Footprint budgets (ADR-0004): stripped linux/amd64 binary <= 15 MB, and
# tardis starts and renders with TERM unset and TERM=dumb under a pty.
# No server is needed: with none running the command bar shows `PING ✗ ...`,
# which still proves the frame rendered.
set -eu
cd "$(dirname "$0")/.."
max=$((15 * 1024 * 1024))
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$out/tardis-linux" .
size=$(wc -c < "$out/tardis-linux")
echo "stripped linux/amd64 binary: $size bytes (limit $max)"
[ "$size" -le "$max" ] || { echo "FAIL: binary over budget"; exit 1; }

# Run a host-native binary under a pty for ~2 s.
go build -o "$out/tardis" .
run_pty() {
	if [ "$(uname)" = Darwin ]; then
		script -q /dev/null "$@"
	else
		script -qec "$*" /dev/null
	fi
}
for t in unset dumb; do
	log="$out/$t.log"
	(
		if [ "$t" = unset ]; then unset TERM; else export TERM=dumb; fi
		run_pty timeout 2 "$out/tardis" >"$log" 2>&1 || true
	)
	if grep -aq "PING" "$log" && grep -aq "127.0.0.1:6379" "$log"; then
		echo "TERM=$t: rendered"
	else
		echo "FAIL: TERM=$t did not render"; cat -v "$log" | head -20; exit 1
	fi
done
