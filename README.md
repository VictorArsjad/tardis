# tardis

tardis (Terminal Access for Remote DIctionary Server) is a lightweight terminal UI for Redis, inspired by k9s: one small static binary you drop into a pod or server, then browse, inspect and fix Redis data with shortcuts instead of memorised commands. Every action shows the exact Redis command it sent — in the command bar, the command log (`L`) and the `?` help — so you get the job done and learn Redis while you work. It is safe by default: it loads keys with `SCAN` only (never `KEYS`), deletes with `UNLINK`, asks before every write, and has a `--readonly` mode for production instances. It runs with `TERM` unset inside `kubectl exec`, needs no terminfo files, and works keyboard-only throughout.

Supported servers: Redis 6.0+ and Valkey 7.2+, standalone instances only (managed single-node and primary/replica endpoints included). Connecting to a Redis Cluster node shows a "Cluster is not supported in v1" screen instead of a partial keyspace.

## Install

### Release binaries

Each release will publish `tar.gz` archives for linux and darwin on amd64 and arm64, plus a `checksums.txt` (SHA-256) covering them, once docs/followup/release.yml is installed as .github/workflows/release.yml:

```sh
sha256sum -c checksums.txt   # macOS: shasum -a 256 -c checksums.txt
tar -xzf tardis_<version>_linux_amd64.tar.gz
./tardis --version
```

The archive contains the `tardis` binary and this README. There are no runtime dependencies: the binary is static (`CGO_ENABLED=0`) and about 10 MB.

### Container image

A multi-arch image will be published to `ghcr.io/victorarsjad/tardis` (distroless, no shell) once docs/followup/release.yml is installed as .github/workflows/release.yml. Run it against a Redis reachable *from the container*: `127.0.0.1` inside a container is the container's own loopback, not your host's, so on Linux use `--network host` to reach a Redis listening on the host:

```sh
docker run --rm -it --network host ghcr.io/victorarsjad/tardis:<tag> -h 127.0.0.1 -p 6379
```

Or join the Docker network your Redis runs on (for example a Compose network) and use its hostname:

```sh
docker run --rm -it --network <compose-network> ghcr.io/victorarsjad/tardis:<tag> -h <redis-hostname> -p 6379
```

Inside Kubernetes, the `kubectl debug` recipe below is the in-cluster path: run tardis as an ephemeral debug container in the Redis pod itself. It shares the pod's network namespace, so there Redis really is reachable on `127.0.0.1`; `--arguments-only` passes the flags after `--` to tardis's entrypoint:

```sh
kubectl debug -it pod/<redis-pod> \
  --image=ghcr.io/victorarsjad/tardis:<tag> \
  --target=<redis-container> \
  --arguments-only -- -h 127.0.0.1 -p 6379
```

### Build from source

The GitHub repository is private, so `go install` does not work publicly. If you have access to the source, build it directly (Go 1.26+ required):

```sh
make check        # vet, staticcheck, race tests, govulncheck
go build -o tardis .
# a release-shaped binary, version injected:
go build -trimpath -ldflags="-s -w -X github.com/VictorArsjad/tardis/internal/version.Version=1.0.0" -o tardis .
```

`make test-integration` runs the tests against real Redis/Valkey servers via Docker Compose, and `make budget` checks the binary-size budget and that tardis renders with `TERM` unset and `TERM=dumb` under a pty. On macOS, `scripts/budget.sh` needs GNU `timeout`: `brew install coreutils` provides it as `gtimeout`, so install with `--with-default-names` (or alias `timeout=gtimeout`).

## Connecting

Flags are redis-cli compatible:

| Flag | Meaning |
|---|---|
| `-h <host>` | Server host (default `127.0.0.1`) |
| `-p <port>` | Server port (default `6379`) |
| `-a <password>` | Password (visible in the process list; prefer `REDISCLI_AUTH` below) |
| `--user <name>` | ACL user name |
| `-n <db>` | Database number (default `0`) |
| `--tls` | Connect over TLS (implied by `rediss://`) |
| `--cacert <file>` | CA certificate for verifying the server |
| `--insecure` | Skip server certificate verification |
| `--readonly` | Start in read-only mode |
| `--minimal` | Start in minimal mode |
| `--version` | Print the logo and version, then exit (plain `tardis v<version>` on ASCII-only terminals) |
| `--help` | Print usage, then exit |

You can also pass a URL positionally, or set one in the environment:

```sh
tardis redis://user:password@host:6379/2
tardis rediss://user:password@host:6380/1     # rediss:// implies TLS
REDIS_URL=redis://host:6379 tardis
REDISCLI_AUTH='secret' tardis -h host          # password without -a
```

Precedence, highest first: flags, positional URL, `REDIS_URL`, defaults (`127.0.0.1:6379`, db 0). `REDISCLI_AUTH` supplies the password when none is given. Prefer `REDISCLI_AUTH` over `-a`: tardis warns that a `-a` password is visible in the process list, like redis-cli. TLS to a managed service usually needs the CA bundle; use `--cacert` for a custom CA, or `--insecure` only when you understand the risk:

```sh
tardis -h cache.example.com -p 6380 --tls --cacert ./ca.pem
tardis rediss://cache.example.com:6380            # system CA bundle
```

Switch database while running with `:db <n>` at the `:` prompt (it sends `SELECT n` and the header updates).

### Reach a pod's Redis from your machine

Run tardis on your laptop against a Redis inside a pod, without exposing the pod:

```sh
# Terminal 1: forward a pod port to localhost
kubectl port-forward pod/<redis-pod> 16379:6379
# Terminal 2:
tardis -h 127.0.0.1 -p 16379
```

A durable alternative that also works through a bastion is an SSH local forward:

```sh
ssh -L 16379:<redis-host>:6379 user@bastion
# in another shell on your machine:
tardis -h 127.0.0.1 -p 16379
```

## Read-only mode

Start with `--readonly` on any instance you must not change (production above all):

```sh
tardis --readonly -h prod-redis.example.com
```

The header shows a padlock, every write shortcut (`d e a t p r`) is hidden and flashes "read-only mode" when pressed, and raw commands that change data are refused. There is deliberately no key to toggle it off at runtime, so a stray keypress cannot leave read-only mode by accident. Note that connecting to a replica in normal mode can still surface `READONLY` errors from the server itself; tardis shows those as flashes.

## Minimal mode

Minimal (zen) mode shows only where you are, the data, and anything unusual or wrong: borders, the hint bar, version/key-count/memory header fields, and info flashes are hidden, TTLs use the short form (`2h`), and the command bar appears only after a write or an error. It starts automatically on terminals with fewer than 24 rows — common for a split `tmux` pane or a short `kubectl exec` window — and can be forced with `--minimal` or toggled at runtime with `z`. Toggling sends no Redis command and keeps your selection, filter and open key. `?` still opens help.

## Safety notes

- **Never `KEYS`.** Keys load with `SCAN ... COUNT 200`, filters with `SCAN MATCH`, collections with `HSCAN`/`SSCAN`/`LRANGE`/`ZRANGE` windows, strings with `GETRANGE`. Big values page with `m` instead of being read whole.
- **Deletes are `UNLINK`.** A typed `:DEL k` is rewritten to `UNLINK k`, and the rewrite is shown before anything runs.
- **Every write confirms.** The dialog shows the exact command, e.g. `UNLINK user:1042 ? [y/N]`, and defaults to No — `y` sends, `n`, Enter or Esc cancels. `:FLUSHDB`/`:FLUSHALL` additionally require typing the database name (or `all`) back. Guarded reads (`HGETALL`, `GET`, … on a large value) first check the size and offer the paged view instead. Admin commands such as `DEBUG`, `SHUTDOWN`, `CONFIG SET` and `MONITOR` are refused in v1.
- **Keyboard only, no surprises.** Bare `q` does nothing, as in k9s; quit with `:q` or `ctrl-c`. Passwords are never written to the command log.
- **Small in a pod.** One static binary, no shell or terminfo needed in the container, renders with `TERM` unset, and has no timers other than the ~5 s header refresh.

## Shortcuts

Keys are fixed in v1 (not remappable) and consistent across views. This table is copied from internal/keymap; the in-app `?` help is generated from keymap at runtime. `?` also lists keys that are unavailable on the connected instance (capability degradation).

| Key | Where | Action | Redis command(s) sent |
|---|---|---|---|
| `j` / `k`, ↓ / ↑ | keys list, value view | Move selection / scroll | none |
| `g` / `G` | keys list, value view | Jump to top / bottom | none |
| `Enter` | keys list | Open key | `TYPE, TTL, STRLEN, GETRANGE` (size + read command per type) |
| `Esc` | keys list (filter active) | Clear the filter | `SCAN 0 COUNT 200` |
| `Esc` | value view | Back to the keys list | none |
| `/` | keys list | Filter keys | `SCAN 0 MATCH <pattern> COUNT 200` |
| `m` | keys list | Load more | `SCAN <cursor> …` |
| `ctrl-r` | keys list | Refresh (restart SCAN) | `SCAN 0 …` |
| `a` | keys list | Add key | `SET NX, HSET, RPUSH, SADD, ZADD` |
| `d` | keys list | Delete key | `UNLINK key` |
| `d` | value view | Delete element | `HDEL` / `LSET`+`LREM` (list) / `SREM` / `ZREM` |
| `e` | value view | Edit string, or selected element | `SET … KEEPTTL` / `HSET` / `LSET` / `SREM`+`SADD` / `ZADD … XX` (score) |
| `a` | value view | Add element | `HSET` / `RPUSH` / `SADD` / `ZADD` |
| `t` | keys list, value view | Set TTL (empty = remove) | `EXPIRE key n` / `PERSIST key` |
| `p` | keys list, value view | Persist (remove TTL) | `PERSIST key` |
| `r` | keys list, value view | Rename | `RENAMENX old new` (`RENAME` only after overwrite confirmation) |
| `y` | keys list, value view | Copy key name (OSC52) | none |
| `f` | value view | Cycle format: text → JSON → hex | none |
| `o` | value view (streams) | Toggle order: oldest / newest first | `XRANGE` / `XREVRANGE` |
| `m` | value view | Load more (next range) | `GETRANGE` / `HSCAN` / `SSCAN` / `LRANGE` / `ZRANGE` / `XRANGE` / `XREVRANGE` |
| `:` | keys list, value view, raw pane | Raw command prompt (in the raw pane: the next command) | the typed command |
| `:db <n>` | keys list, value view | Switch database | `SELECT n` |
| `L` | keys list, value view | Open command log | none |
| `L` | command log | Close the log | none |
| `z` | keys list, value view | Toggle minimal mode | none |
| `?` | keys list, value view | Help | none |
| `:q` | keys list, value view | Quit | none |
| `ctrl-c` | everywhere | Quit | none |

Inside dialogs and overlays the keys are:

| Key | Where | Action |
|---|---|---|
| `y` | confirm dialog | Send the command shown |
| `n` / `Esc` / `Enter` | confirm dialog | Cancel (default is No) |
| `n` / `Esc` / `Enter` | confirm dialog opened from the editor | Returns to the editor (without saving) |
| `Enter` | type-back dialog (FLUSHDB/FLUSHALL) | Confirms only if the typed text matches |
| `Esc` | type-back dialog (FLUSHDB/FLUSHALL) | Cancel |
| `y` / `Enter` | large-value dialog | Open the value in the paged view |
| `n` / `Esc` | large-value dialog | Cancel |
| `ctrl-s` | editor | Save: open the confirm dialog |
| `Esc` | editor | Cancel editing |
| `Esc` / `?` | help | Close help |
| `j` / `k`, ↓ / ↑ | command log, type chooser, raw pane | Move selection / scroll |
| `g` / `G` | command log, raw pane | Jump to top / bottom (oldest / newest in the log) |
| `a` | command log | Hide / show auto (header-refresh) commands |
| `y` | command log | Copy the selected command |
| `PgDn` / `PgUp` | raw command pane | Scroll a page |
| `Enter` | type chooser | Choose the type |
| `Esc` | command log, raw pane, chooser | Close / cancel (`L` also closes the log) |

## Development

`docs/PRD.md` is the v1 specification (requirement IDs such as `KEYS-11`, acceptance criteria `AC-n`), `GLOSSARY.md` the shared vocabulary, and `docs/adr/` the architecture decisions. `make check` is the gate: vet, staticcheck, race-tested unit/model/golden tests and govulncheck. Release artifacts are built with [GoReleaser](https://goreleaser.com) from `.goreleaser.yaml` (`goreleaser release --snapshot --clean` builds everything locally without publishing); once docs/followup/release.yml is installed as .github/workflows/release.yml, pushing a `v*` tag will run it to publish the GitHub Release and the multi-arch container image. Until then, no workflow in the merged tree publishes anything.
