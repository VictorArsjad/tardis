# 01: Walking skeleton (M0 spike)

**What to build:** Running `tardis` against a local Redis at 127.0.0.1:6379 opens the k9s-style frame: header above the border, an empty bordered body, hint bar and command bar below. tardis sends `PING` and the command bar shows `PING   ✓ 1 item  <latency>`. `q` and ctrl-c quit. Every Redis call goes through the executor, which records each command (time, args, ok/error, items, latency, auto flag). This is the M0 gate in PRD §9: if the measurements fail, stop and revisit ADR-0001.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [x] A Go module `github.com/VictorArsjad/tardis` builds a static binary with `CGO_ENABLED=0` (NFR-1).
- [x] All Redis access goes through one executor interface: run a command, run a pipeline, each with a context and a 5 s default timeout. It has a real go-redis implementation and a scripted fake, and both record commands the same way.
- [x] Redis calls run as Bubble Tea commands; `Update` never blocks (NFR-15).
- [x] The command bar shows the last recorded command with ✓/✗, item count and latency (CMD-1).
- [x] A model test drives the root model with the fake executor: window size, then `q`. It asserts the screen text and the recorded `PING`.
- [x] Measured and written into this ticket's Comments: stripped binary size (≤ ~15 MB, NFR-2), idle RSS (≤ ~30 MB, NFR-3), startup with `TERM` unset and `TERM=dumb` falling back to 80x24 (NFR-5).
- [x] If any measurement fails, record it and set Status to `needs-info` instead of closing.
- [ ] `make check` passes (once ticket 02 exists).

## Comments

**Implementation (agent):** `internal/executor` (interface, shared recorder, go-redis `Redis`, scripted `Fake`), `internal/app` (root model), `main.go` (hardcoded 127.0.0.1:6379 until ticket 03). `go vet ./...` and `go test -race ./...` pass. `make check` is not ticked: it doesn't exist until ticket 02.

**M0 measurements** (darwin/arm64, Go 1.27.3, Redis 7.0 local), all pass:

| Target | Result | Limit |
|--------|--------|-------|
| Stripped static binary (`CGO_ENABLED=0 -ldflags='-s -w'`) | 8.5 MiB | ≤ ~15 MB (NFR-2) |
| Idle RSS after ~3 s, under `script` pty | 17.5 MiB | ≤ ~30 MB (NFR-3) |
| `TERM` unset | renders; frame is 80 wide, 21 body rows (24 total); command bar `PING   ✓ 1 item  10.1ms` | renders at 80x24 (NFR-5) |
| `TERM=dumb` | same; `PING   ✓ 1 item  4.0ms` | renders at 80x24 (NFR-5) |

Decisions the ticket left open: the recorder lives in the executor wrappers (shared by real and fake), not in a go-redis hook; a hook can be added when the trace layer arrives. A nil reply (`redis.Nil`) counts as OK with 0 items. Test helper strips ANSI from `View().Content` because lipgloss v2 emits colour regardless of profile.
