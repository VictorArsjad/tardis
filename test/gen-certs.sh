#!/bin/sh
# Generates a throwaway CA and server certificate for the TLS test server.
# Output goes to test/certs/ (gitignored). Keys are never committed.
set -eu
dir="$(cd "$(dirname "$0")" && pwd)/certs"
[ -f "$dir/ca.crt" ] && [ -f "$dir/server.crt" ] && exit 0
mkdir -p "$dir"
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
