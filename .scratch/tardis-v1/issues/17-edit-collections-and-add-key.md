# 17: Edit lists, sets, sorted sets; add key

**What to build:** The user edits, adds and deletes elements in lists, sets and sorted sets, and creates new keys of any core data type from the keys list.

**Blocked by:** 12 (List and sorted set value views), 16 (Edit strings and hashes)

**Status:** resolved

- [x] List: `e` → `LSET`; `a` → `RPUSH`; `d` removes exactly the selected index with `LSET key <idx> <tombstone>` then `LREM key 1 <tombstone>`, shown together in one dialog and sent as one MULTI/EXEC (EDIT-3). The window between the last LINDEX and the MULTI is inherent: if the list shifts in it, LSET overwrites a different item and LREM deletes it (best effort).
- [x] Set: `a` → `SADD`; `d` → `SREM`; `e` → `SREM` + `SADD` shown together (EDIT-4).
- [x] Sorted set: `e` score → `ZADD key XX score member`; `a` → `ZADD`; `d` → `ZREM`.
- [x] `a` in the keys list prompts for key name, data type, then value: string → `SET key value NX`; others via the type's first-element command (EDIT-5).
- [x] A test proves list delete removes the selected index when the same value appears earlier in the list.
- [x] AC-7 integration tests for list, set and sorted set.
- [x] `make check` passes.

## Follow-ups

- `askState` dispatch (write.go): `kind`/`name` plus the `submit` closure are two ways to say what a prompt's answer does. Ticket 17's prompts (score, key name, hash field) use `submit`; `t` and `r` still use `kind`/`name`. Move them to `submit` and drop `kind`/`name`. Deferred: ticket 19 is editing write.go. (17 only removed the `AddElem` case of `askKey`, which the hash add no longer uses.)
- The integration tests sleep 350 ms of real time to pass the reply-opened dialog's `replyGrace` (a const). An injectable grace would remove the sleeps.
