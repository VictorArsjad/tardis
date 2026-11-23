# 20: Read-only mode

**What to build:** Started with `--readonly`, tardis refuses every command that changes data, hides the write shortcuts, and shows a padlock in the header.

**Blocked by:** 17 (Edit lists, sets, sorted sets; add key), 19 (Guarded commands)

**Status:** ready-for-agent

- [ ] Write keys (`d e a t p r`) are hidden from the hint bar and help, and pressing one flashes "read-only mode" (READ-1).
- [ ] Raw writes are refused with a message, e.g. `:SET a b` (READ-2, RAW-7).
- [ ] The header shows 🔒, or `[RO]` where the terminal can't render it (READ-3, HEAD-4).
- [ ] There is no runtime toggle (READ-4).
- [ ] AC-15 test; the command trace shows no write commands sent in read-only mode.
- [ ] `make check` passes.
