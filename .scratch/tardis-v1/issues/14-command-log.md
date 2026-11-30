# 14: Command log

**What to build:** `L` opens the command log: every Redis command tardis sent this session, oldest at the top, with time, command, ✓/✗, items and latency.

**Blocked by:** 08 (Navigation, layout, keymap and help)

**Status:** ready-for-agent

- [ ] Background commands are marked `auto`; `a` toggles hiding them (CMD-2, CMD-3, AC-17).
- [ ] Capped at 5,000 entries; argument values over 128 bytes are shortened in the display (CMD-4).
- [ ] `y` copies the selected command with OSC52 (CMD-5). Ticket 06 already did the executor side: a `Record` keeps its arguments whole (password redacted); `Record.Full()` is the command to copy and `Record.Display()` shortens each argument to 128 bytes for the log. The history is a ring of 5,000 records (`executor.HistoryCap`), so the log reads `Records()` and needs no cap of its own.
- [ ] `AUTH` and passwords never appear (CMD-6, NFR-12).
- [ ] Refused commands appear in the log, marked as refused.
- [ ] `make check` passes.
