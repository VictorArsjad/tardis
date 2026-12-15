# 16: Edit strings and hashes

**What to build:** The user edits a string or a hash field in a built-in text area, adds or deletes hash fields, and sees the exact command before it runs. What they typed is saved byte for byte.

**Blocked by:** 11 (Hash and set value views), 15 (Write foundation: confirm dialog and key actions)

**Status:** resolved

- [x] `e` on a string → text area, `ctrl-s` saves → `SET key value KEEPTTL`; Esc cancels (EDIT-4, EDIT-9).
- [x] `e` on a hash field → `HSET key field value`; `a` adds a field → `HSET`; `d` deletes → `HDEL` (EDIT-3, EDIT-5).
- [x] Editing a JSON-formatted value validates it and warns, without blocking, if invalid (EDIT-10).
- [x] The saved bytes equal the typed input; unchanged values are never rewritten (VIEW-11, AC-11).
- [x] AC-7 integration tests for string and hash.
- [x] `make check` passes.

## Notes

- The saved bytes equal the typed bytes, with one exception: a pasted lone CR is stored as LF (CRLF is kept), for terminals that send CR for a line break.
- The confirm dialog abbreviates only the value argument of an edit write (over 200 runes: cut + `…(N bytes)`); the command sent is whole.
- Edits are last-write-wins: nothing checks that the value is still what the pane showed when it was read.
- The "exists, will be overwritten" note for an added field knows only the fields of the window on screen (best effort).
- After a write on a large hash the value is read again from its first page; the changed field is selected again when it is on it, otherwise a flash says the view is back at the first page.
