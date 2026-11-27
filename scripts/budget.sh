#!/bin/sh
# Footprint budgets (ADR-0004): stripped linux/amd64 binary <= 15 MB, and
# tardis starts and renders with TERM unset and TERM=dumb under a pty.
# tardis refuses to start the UI when it cannot connect (CONN-9), so the render
# check talks to scripts/fake-redis.py on a free port; no real Redis is needed
# and the developer's own Redis on 6379 is never touched.
set -eu
cd "$(dirname "$0")/.."
max=$((15 * 1024 * 1024))
out="$(mktemp -d)"
fake_pid=""
trap 'rm -rf "$out"; [ -z "$fake_pid" ] || kill "$fake_pid" 2>/dev/null || true' EXIT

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
scripts/fake-redis.py >"$out/port" &
fake_pid=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do [ -s "$out/port" ] && break; sleep 0.5; done
port=$(cat "$out/port")
[ -n "$port" ] || { echo "FAIL: fake server did not start"; exit 1; }
for t in unset dumb; do
	log="$out/$t.log"
	(
		if [ "$t" = unset ]; then unset TERM; else export TERM=dumb; fi
		run_pty timeout 2 "$out/tardis" -p "$port" >"$log" 2>&1 || true
	)
	if grep -aq "PING" "$log" && grep -aq "127.0.0.1:$port" "$log"; then
		echo "TERM=$t: rendered"
	else
		echo "FAIL: TERM=$t did not render"; cat -v "$log" | head -20; exit 1
	fi
done
