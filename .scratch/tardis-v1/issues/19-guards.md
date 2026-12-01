# 19: Guarded commands

**What to build:** Dangerous raw commands are refused, rewritten or confirmed, as ADR-0003 and the RAW-5 table say. The user always sees the command tardis actually sends.

**Blocked by:** 15 (Write foundation: confirm dialog and key actions), 18 (Raw commands)

**Status:** ready-for-agent

- [ ] `KEYS` refused with a hint to use `SCAN 0 MATCH <pattern>` or `/` (AC-13).
- [ ] `DEL k…` rewritten to `UNLINK k…`, shown in the command bar and the dialog (AC-13).
- [ ] `FLUSHDB` requires typing the database name (e.g. `db0`); `FLUSHALL` requires `all` (AC-13).
- [ ] `HGETALL`, `SMEMBERS`, `LRANGE k 0 -1`, `ZRANGE k 0 -1`, `XRANGE k - +` and `GET` check size first; over the threshold a dialog shows the size and offers the paged view.
- [ ] Excluded admin commands refused with "not available in tardis v1" (AC-14). Blocking commands refused (RAW-9).
- [ ] Write detection uses `COMMAND INFO` flags, falling back to a built-in write list; unknown commands count as writes (RAW-8).
- [ ] Raw writes go through the EDIT-1 confirmation (RAW-6).
- [ ] The test guard (the `executor` forbidden-command check that `NewFake(t)` from ticket 06 registers automatically) treats `FLUSHDB` as forbidden. Add an explicit exemption for a confirmed `FLUSHDB`, meaning the user typed the database name back. An unconfirmed `FLUSHDB` must still fail the test. A test covers both cases.
- [ ] The guard classifier has table-driven tests; the ticket-18 allowlist is removed.
- [ ] `make check` passes.
