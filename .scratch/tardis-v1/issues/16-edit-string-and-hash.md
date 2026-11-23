# 16: Edit strings and hashes

**What to build:** The user edits a string or a hash field in a built-in text area, adds or deletes hash fields, and sees the exact command before it runs. What they typed is saved byte for byte.

**Blocked by:** 11 (Hash and set value views), 15 (Write foundation: confirm dialog and key actions)

**Status:** ready-for-agent

- [ ] `e` on a string → text area, `ctrl-s` saves → `SET key value KEEPTTL`; Esc cancels (EDIT-4, EDIT-9).
- [ ] `e` on a hash field → `HSET key field value`; `a` adds a field → `HSET`; `d` deletes → `HDEL` (EDIT-3, EDIT-5).
- [ ] Editing a JSON-formatted value validates it and warns, without blocking, if invalid (EDIT-10).
- [ ] The saved bytes equal the typed input; unchanged values are never rewritten (VIEW-11, AC-11).
- [ ] AC-7 integration tests for string and hash.
- [ ] `make check` passes.
