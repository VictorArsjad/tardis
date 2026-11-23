# 17: Edit lists, sets, sorted sets; add key

**What to build:** The user edits, adds and deletes elements in lists, sets and sorted sets, and creates new keys of any core data type from the keys list.

**Blocked by:** 12 (List and sorted set value views), 16 (Edit strings and hashes)

**Status:** ready-for-agent

- [ ] List: `e` → `LSET`; `a` → `RPUSH`; `d` removes exactly the selected index with `LSET key <idx> <tombstone>` then `LREM key 1 <tombstone>`, shown together in one dialog (EDIT-3).
- [ ] Set: `a` → `SADD`; `d` → `SREM`; `e` → `SREM` + `SADD` shown together (EDIT-4).
- [ ] Sorted set: `e` score → `ZADD key XX score member`; `a` → `ZADD`; `d` → `ZREM`.
- [ ] `a` in the keys list prompts for key name, data type, then value: string → `SET key value NX`; others via the type's first-element command (EDIT-5).
- [ ] A test proves list delete removes the selected index when the same value appears earlier in the list.
- [ ] AC-7 integration tests for list, set and sorted set.
- [ ] `make check` passes.
