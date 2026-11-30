#!/bin/sh
# Footprint budgets (ADR-0004): stripped linux/amd64 binary <= 15 MB, and
# tardis starts and renders with TERM unset and TERM=dumb under a pty.
# tardis refuses to start the UI when it cannot connect (CONN-9), so the render
# check needs a Redis at TARDIS_BUDGET_ADDR (default 127.0.0.1:6379, the CI
# service container). `make budget` starts the compose server on :16379 and
# sets it, so a developer's own Redis on 6379 is never touched.
set -eu
cd "$(dirname "$0")/.."
max=$((15 * 1024 * 1024))
out="$(mktemp -d)"
addr="${TARDIS_BUDGET_ADDR:-127.0.0.1:6379}"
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
		run_pty timeout 2 "$out/tardis" -h "${addr%:*}" -p "${addr##*:}" >"$log" 2>&1 || true
	)
	if grep -aq "SCAN 0 COUNT 200" "$log" && grep -aq "$addr" "$log"; then
		echo "TERM=$t: rendered"
	else
		echo "FAIL: TERM=$t did not render"; cat -v "$log" | head -20; exit 1
	fi
done
