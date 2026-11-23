# 14: Command log

**What to build:** `L` opens the command log: every Redis command tardis sent this session, oldest at the top, with time, command, ✓/✗, items and latency.

**Blocked by:** 08 (Navigation, layout, keymap and help)

**Status:** ready-for-agent

- [ ] Background commands are marked `auto`; `a` toggles hiding them (CMD-2, CMD-3, AC-17).
- [ ] Capped at 5,000 entries; argument values over 128 bytes are shortened in the display (CMD-4).
- [ ] `y` copies the selected command with OSC52 (CMD-5). It copies the full command, so records must keep full arguments (with a sane memory cap) and shorten only when displayed. Ticket 01's executor shortens arguments to 40 characters at record time; move that shortening to display time, using 128 bytes in the log per CMD-4.
- [ ] `AUTH` and passwords never appear (CMD-6, NFR-12).
- [ ] Refused commands appear in the log, marked as refused.
- [ ] `make check` passes.
