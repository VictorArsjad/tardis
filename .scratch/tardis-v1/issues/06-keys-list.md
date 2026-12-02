# 06: Keys list

**What to build:** The bordered body shows the keyspace as a flat list with KEY, TYPE and TTL columns, loaded page by page with `SCAN`. The user moves with `j`/`k`/arrows/`g`/`G`, loads more with `m`, and restarts with ctrl-r.

**Blocked by:** 02 (Regression gate: make check and CI)

**Status:** resolved

- [x] `SCAN <cursor> COUNT 200`, never `KEYS` (KEYS-2, ADR-0003).
- [x] TYPE and TTL for each page come from one pipeline (KEYS-3).
- [x] TTL shows `-1 (none)` or `7200 (2h)` (KEYS-5).
- [x] `m` loads the next page; ctrl-r restarts from cursor 0 (KEYS-8).
- [x] The list is capped at 10,000 keys with a flash "list capped, narrow your filter" (KEYS-9).
- [x] Non-UTF-8 key names show as `\xNN` and stay selectable (KEYS-10).
- [x] Keys of a module type or HyperLogLog are labelled "unsupported type" (KEYS-7, AC-9 listing part).
- [x] Selection is a full-width highlight.
- [x] Integration test with 1M seeded keys: the first page arrives and `m` works (AC-5; the < 200 ms target is a benchmark, not a gate).
- [x] `make check` passes.

Change after review: the loading note `scanning…` moved from the column header row to the top border, between the database title and the flash (KEYS-12, owner approved).
