# 15: Write foundation: confirm dialog and key actions

**What to build:** Every write shows a confirmation dialog with the exact command, default No. In the keys list and value view: `d` deletes the key with `UNLINK`, `t` sets a TTL, `p` removes it, `r` renames, `y` copies the key name.

**Blocked by:** 08 (Navigation, layout, keymap and help)

**Status:** resolved

- [x] The confirmation shows exactly the command(s) the executor will send; `y` confirms; `n`, Enter or Esc cancel (EDIT-1, AC-12).
- [x] `d` in the keys list → `UNLINK key` (EDIT-2).
- [x] `t` prompts for seconds → `EXPIRE key n`; empty or `-1` → `PERSIST key`; `p` → `PERSIST key` (EDIT-6).
- [x] `r` → `RENAMENX old new`; if the target exists, offer `RENAME` with an overwrite confirmation that says data will be lost (EDIT-7).
- [x] `y` copies the key name with OSC52 and flashes "copied" (EDIT-8).
- [x] After a write, the key and the header key count refresh (EDIT-11).
- [x] A `READONLY` error from a replica shows as a flash (READ-5).
- [x] The keymap marks these as write keys.
- [x] `make check` passes.
