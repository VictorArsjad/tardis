# 01: Walking skeleton (M0 spike)

**What to build:** Running `tardis` against a local Redis at 127.0.0.1:6379 opens the k9s-style frame: header above the border, an empty bordered body, hint bar and command bar below. tardis sends `PING` and the command bar shows `PING   ✓ 1 item  <latency>`. `q` and ctrl-c quit. Every Redis call goes through the executor, which records each command (time, args, ok/error, items, latency, auto flag). This is the M0 gate in PRD §9: if the measurements fail, stop and revisit ADR-0001.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] A Go module `github.com/VictorArsjad/tardis` builds a static binary with `CGO_ENABLED=0` (NFR-1).
- [ ] All Redis access goes through one executor interface: run a command, run a pipeline, each with a context and a 5 s default timeout. It has a real go-redis implementation and a scripted fake, and both record commands the same way.
- [ ] Redis calls run as Bubble Tea commands; `Update` never blocks (NFR-15).
- [ ] The command bar shows the last recorded command with ✓/✗, item count and latency (CMD-1).
- [ ] A model test drives the root model with the fake executor: window size, then `q`. It asserts the screen text and the recorded `PING`.
- [ ] Measured and written into this ticket's Comments: stripped binary size (≤ ~15 MB, NFR-2), idle RSS (≤ ~30 MB, NFR-3), startup with `TERM` unset and `TERM=dumb` falling back to 80x24 (NFR-5).
- [ ] If any measurement fails, record it and set Status to `needs-info` instead of closing.
- [ ] `make check` passes (once ticket 02 exists).
