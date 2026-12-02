# 09: Command prompt and :db

**What to build:** `:` opens a prompt at the bottom. `:db <n>` switches database with `SELECT`, and the header and keyspace update. `:q` quits.

**Blocked by:** 06 (Keys list)

**Status:** resolved

- [x] Internal commands are `:db <n>` and `:q`; any other input is reserved for raw commands (ticket 18) and shows "not implemented yet" until then (RAW-4).
- [x] `:db <n>` sends `SELECT n` and reloads the keyspace; the header shows the new database (CONN-6).
- [x] Tab completes database numbers for `:db`.
- [x] Up/down walk the session's prompt history (RAW-2, history part).
- [x] Esc closes the prompt.
- [x] Bare `q` no longer quits (ticket 01 bound it; the PRD changed to `:q`, matching k9s). The hint bar shows `:q quit`. The ticket-01 model test that quits with `q` is changed to `:q` + Enter, plus a test that bare `q` does nothing.
- [x] `make check` passes.
