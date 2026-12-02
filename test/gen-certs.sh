#!/bin/sh
# Generates a throwaway CA and server certificate for the TLS test server.
# Output goes to $TARDIS_TEST_CERTS (the Makefile sets it to a per-user cache
# shared by every checkout), or to test/certs/ (gitignored) for a direct run.
# Keys are never committed.
set -eu
dir="${TARDIS_TEST_CERTS:-$(cd "$(dirname "$0")" && pwd)/certs}"
mkdir -p "$dir"
dir="$(cd "$dir" && pwd)"
# Worktrees may run this at the same time. A lock keeps them from writing a CA
# and a server cert signed by different CAs. A lock left by a killed run needs
# a manual rmdir.
lock="$dir/.gen.lock"
until mkdir "$lock" 2>/dev/null; do sleep 1; done
trap 'rmdir "$lock"' EXIT
# Reuse the certs while the server cert is valid for at least another day.
if [ -f "$dir/ca.crt" ] && [ -f "$dir/server.crt" ] &&
  openssl x509 -checkend 86400 -noout -in "$dir/server.crt" >/dev/null 2>&1; then
  exit 0
fi
cd "$dir"
openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj "/CN=tardis-test-ca" \
  -keyout ca.key -out ca.crt 2>/dev/null
openssl req -newkey rsa:2048 -nodes -subj "/CN=localhost" -keyout server.key -out server.csr 2>/dev/null
printf 'subjectAltName=DNS:localhost,IP:127.0.0.1\n' > san.ext
openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 30 \
  -extfile san.ext -out server.crt 2>/dev/null
# The server runs as a non-root user inside the container; these are test-only keys.
chmod 644 ca.crt server.crt server.key
echo "certs written to $dir"
# A running TLS server loaded the old files at startup; restart it to use these.
echo "if the TLS server was already running, run: make test-down"
