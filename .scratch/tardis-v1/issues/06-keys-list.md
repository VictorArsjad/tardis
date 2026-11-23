# 06: Keys list

**What to build:** The bordered body shows the keyspace as a flat list with KEY, TYPE and TTL columns, loaded page by page with `SCAN`. The user moves with `j`/`k`/arrows/`g`/`G`, loads more with `m`, and restarts with ctrl-r.

**Blocked by:** 02 (Regression gate: make check and CI)

**Status:** ready-for-agent

- [ ] `SCAN <cursor> COUNT 200`, never `KEYS` (KEYS-2, ADR-0003).
- [ ] TYPE and TTL for each page come from one pipeline (KEYS-3).
- [ ] TTL shows `-1 (none)` or `7200 (2h)` (KEYS-5).
- [ ] `m` loads the next page; ctrl-r restarts from cursor 0 (KEYS-8).
- [ ] The list is capped at 10,000 keys with a flash "list capped, narrow your filter" (KEYS-9).
- [ ] Non-UTF-8 key names show as `\xNN` and stay selectable (KEYS-10).
- [ ] Keys of a module type or HyperLogLog are labelled "unsupported type" (KEYS-7, AC-9 listing part).
- [ ] Selection is a full-width highlight.
- [ ] Integration test with 1M seeded keys: the first page arrives and `m` works (AC-5; the < 200 ms target is a benchmark, not a gate).
- [ ] `make check` passes.
