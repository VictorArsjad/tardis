# 02: Regression gate: make check and CI

**What to build:** Every change, from a person or an AI agent, runs through the same gate locally (`make check`) and in GitHub Actions, as ADR-0004 describes. After this ticket, a regression in safety, layout, compatibility or footprint turns CI red.

**Blocked by:** 01 (Walking skeleton (M0 spike))

**Status:** ready-for-agent

- [ ] `make check` runs `go vet`, `staticcheck`, `go test -race ./...` and `govulncheck`.
- [ ] `make test-integration` brings up the Docker Compose file (plain server :6379, TLS server :6380 with certs generated at setup, one cluster-mode node :7000), runs `go test -tags integration ./...`, then tears it down. The image comes from `REDIS_IMAGE`.
- [ ] The GitHub Actions workflow runs `make check`, the integration job for each of `redis:6.0`, `redis:7.4`, `valkey/valkey:7.2` and `valkey/valkey:8`, and the budget job.
- [ ] Integration tests read `TARDIS_TEST_REDIS`, `TARDIS_TEST_REDIS_TLS` and `TARDIS_TEST_REDIS_CLUSTER`. A missing variable skips the test locally and fails it when `CI=true`.
- [ ] A suite-wide trace check fails any test in which a forbidden command is sent: `KEYS`, `DEL`, or an excluded admin command (NFR-10). A deliberate test proves the check fires.
- [ ] A golden screen test renders the walking skeleton at 80x24 and 120x40 with `NO_COLOR` and compares it to saved files. `go test ./... -update` rewrites them.
- [ ] The budget job fails if the stripped linux/amd64 binary exceeds 15 MB, or if tardis fails to start and render with `TERM` unset or `TERM=dumb`.
- [ ] One integration test runs the walking skeleton's `PING` against every matrix image.
- [ ] `make check` passes.
