# 19: Guarded commands

**What to build:** Dangerous raw commands are refused, rewritten or confirmed, as ADR-0003 and the RAW-5 table say. The user always sees the command tardis actually sends.

**Blocked by:** 15 (Write foundation: confirm dialog and key actions), 18 (Raw commands)

**Status:** resolved

- [x] `KEYS` refused with a hint to use `SCAN 0 MATCH <pattern>` or `/` (AC-13).
- [x] `DEL k…` rewritten to `UNLINK k…`, shown in the command bar and the dialog (AC-13).
- [x] `FLUSHDB` requires typing the database name (e.g. `db0`); `FLUSHALL` requires `all` (AC-13).
- [x] `HGETALL`, `SMEMBERS`, `LRANGE k 0 -1`, `ZRANGE k 0 -1`, `XRANGE k - +` and `GET` check size first; over the threshold a dialog shows the size and offers the paged view.
- [x] Excluded admin commands refused with "not available in tardis v1" (AC-14). Blocking commands refused (RAW-9).
- [x] Write detection uses `COMMAND INFO` flags, falling back to a built-in write list; unknown commands count as writes (RAW-8).
- [x] Raw writes go through the EDIT-1 confirmation (RAW-6).
- [x] The test guard (the `executor` forbidden-command check that `NewFake(t)` from ticket 06 registers automatically) treats `FLUSHDB` as forbidden. Add an explicit exemption for a confirmed `FLUSHDB`, meaning the user typed the database name back. An unconfirmed `FLUSHDB` must still fail the test. A test covers both cases.
- [x] The guard classifier has table-driven tests; the ticket-18 allowlist is removed.
- [x] `make check` passes.

## Notes from ticket 18

- The ticket-18 allowlist is `internal/guard`: `Guard{DB, ReadOnly}.Classify(args) Verdict` with only `Allow` and `Refuse`. Add kinds and their payloads (rewrite args, confirm, type-back text, size check) to `Verdict`; `runRaw` in `app/raw.go` is the one caller to teach. Remove the allowlist, `msg.RawNotYet`, and the SCAN `COUNT` and `GETRANGE` range checks only when the classifier covers them (a huge `SCAN COUNT` and `MEMORY USAGE k SAMPLES 0` block the server).
- `HGET`, `HMGET` and `LINDEX` were left off the allowlist: one element can be of any size. Size-check them (`HSTRLEN`, or an `LINDEX` bound) before allowing them.
- The raw reply of a confirmed write must go to the raw pane (`rawReplied`), not to `wrote()`'s flash.
- `SELECT`, `MULTI`/`WATCH`, `HELLO`, `CLIENT SETNAME` and `SUBSCRIBE` change the state of a pooled connection; keep them refused (or pin a connection first).

## Notes for ticket 20

`app.Options.ReadOnly` feeds `guard.Guard.ReadOnly`; the raw prompt already refuses every write verdict (DEL, FLUSHDB, FLUSHALL, anything COMMAND INFO or the built-in list calls a write) with `msg.RawReadOnly`. Ticket 20's job here is one line: set `Options.ReadOnly` from `--readonly` in main.

## Integration notes

Between tickets 19 (guards, PR #25) and 21 (capabilities, PR #26); when the two meet:

- A **denied `COMMAND INFO`** (unknown command, NOPERM, `caps.CommandInfo` unavailable) must fall back to the built-in write table (RAW-8); it must never classify an unknown command as "read".
- A **denied size command** (STRLEN/HLEN/LLEN/SCARD/ZCARD/XLEN; `caps.Size` unavailable, or a denied reply) inside a guard check must **refuse** the command; it must never skip the check or read unbounded.
- Raw commands are sent with `executor.Cmd{Raw: true}` (ticket 21): the recorder never counts a refused raw reply as a denied capability, so `:SCAN 0` refused cannot end the session. Guard-internal helper calls (COMMAND INFO, size checks) are tardis's own: send them with `Auto: true` and not `Raw`, so their refusal does mark the capability.
