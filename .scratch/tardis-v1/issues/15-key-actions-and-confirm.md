# 15: Write foundation: confirm dialog and key actions

**What to build:** Every write shows a confirmation dialog with the exact command, default No. In the keys list and value view: `d` deletes the key with `UNLINK`, `t` sets a TTL, `p` removes it, `r` renames, `y` copies the key name.

**Blocked by:** 08 (Navigation, layout, keymap and help)

**Status:** ready-for-agent

- [ ] The confirmation shows exactly the command(s) the executor will send; `y` confirms; `n`, Enter or Esc cancel (EDIT-1, AC-12).
- [ ] `d` in the keys list → `UNLINK key` (EDIT-2).
- [ ] `t` prompts for seconds → `EXPIRE key n`; empty or `-1` → `PERSIST key`; `p` → `PERSIST key` (EDIT-6).
- [ ] `r` → `RENAMENX old new`; if the target exists, offer `RENAME` with an overwrite confirmation that says data will be lost (EDIT-7).
- [ ] `y` copies the key name with OSC52 and flashes "copied" (EDIT-8).
- [ ] After a write, the key and the header key count refresh (EDIT-11).
- [ ] A `READONLY` error from a replica shows as a flash (READ-5).
- [ ] The keymap marks these as write keys.
- [ ] `make check` passes.
