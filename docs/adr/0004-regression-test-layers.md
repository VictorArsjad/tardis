# Regression tests in layers, gated by `make check` and CI from M0

Changes come from people and from AI agents, so every change must pass the same automatic gate before it merges. The gate is `make check` locally and the same targets in CI. CI exists from M0, not M4.

| Layer | What it checks | Tool | Needs Redis |
|-------|----------------|------|-------------|
| Unit | Pure logic: TTL text (`7200 (2h)`), command building, guard rules, URL/flag parsing, format detection | `go test`, table-driven | no |
| Model | Key presses go into `Update`; assert the new state and the Redis command it would send | `go test`, Redis behind an interface with a fake | no |
| Golden screens | `View()` at fixed sizes (80x24, 120x40) with `NO_COLOR`, compared to `testdata/*.golden`. `go test ./... -update` rewrites them; the diff shows up in review | `go test` | no |
| Command trace | A go-redis hook records every command sent. Tests assert the exact sequence (e.g. `EXISTS` then `TYPE`, `UNLINK` not `DEL`). One suite-wide check fails if any NFR-10 forbidden command is ever sent | go-redis `Hook` | yes |
| Integration | Real behaviour against real servers, behind the `integration` build tag | CI service containers: Redis 6.0, 7.x, Valkey 7.2, 8 | yes |
| Budgets | Stripped binary ≤ 15 MB; starts and renders with `TERM` unset and `TERM=dumb` | CI script | no |
| Static | `go vet`, `staticcheck`, `go test -race`, `govulncheck` | CI | no |

Test names carry the requirement or AC ID (`TestAC13_KeysRefused`, `TestKEYS11_ExactLookup`), so `go test -run AC13` finds the guard for a criterion and a missing ID is easy to spot.

## Redis in CI

- One `docker compose` file (`test/compose.yaml`) starts the servers both locally and in CI. GitHub Actions `services:` can't pass server arguments, and TLS, cluster mode and `enable-debug-command` all need them.
- Compose runs three containers: plain (port 6379), TLS (6380, certs generated in the job) and one cluster-mode node (7000, used only for the "not supported" check). The image comes from `REDIS_IMAGE`, so the CI matrix is just a list of images: `redis:6.0`, `redis:7.4`, `valkey/valkey:7.2`, `valkey/valkey:8`.
- Tests find servers through `TARDIS_TEST_REDIS`, `TARDIS_TEST_REDIS_TLS` and `TARDIS_TEST_REDIS_CLUSTER`. Locally a missing variable skips the test. In CI (`CI=true`) it fails, so a broken setup can't pass by skipping everything.
- Isolation: each matrix entry has its own containers. Each test gets its own key prefix and cleans up after itself. Tests that need an empty database take one of DB 1–15 and run `FLUSHDB` there.
- ACL cases (AC-16) create a restricted user with `ACL SETUSER` during setup, so they need no extra container.
- Large data (1M keys, a 100 MB string, a 5M-element hash) is seeded with pipelined writes. Those tests check correctness and memory growth. Latency targets (< 200 ms) are measured as benchmarks and reported, not used as pass/fail, because shared CI runners are too noisy.

## Consequences

- Redis access sits behind a small interface from day one, so the model layer is testable without a server. Integration tests cover the real client.
- Golden files make layout changes visible. Updating them is a deliberate step and must be mentioned in the commit message.
- Fixing a bug starts with a test that fails on the bug. Tests are never deleted or skipped to make the gate pass.
- No miniredis: it doesn't support `OBJECT ENCODING`, `MEMORY USAGE`, ACL errors and other things tardis depends on, so it would give false passes. Docker is needed only for the integration layer.
