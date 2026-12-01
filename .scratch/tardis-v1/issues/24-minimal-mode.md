# 24: Minimal mode

**What to build:** A minimal mode for small terminals. It shows only `host:port`, `dbN` and the data, plus anything unusual or wrong. `z` toggles it, `--minimal` starts in it, and it starts on automatically below 24 rows. Full mode is unchanged. Requirements: MIN-1..9 (PRD 4.11), mockup (i).

**Blocked by:** 05 (Header), 06 (Keys list), 08 (Navigation, layout, keymap and help), 14 (Command log)

**Status:** ready-for-agent

- [ ] One layout-mode value (minimal or full) is decided in the root app from `--minimal`, the terminal height (< 24 rows) and `z`. An explicit `--minimal` or `z` wins over the automatic choice (MIN-7). Views read this value; no view checks the height or the flag itself.
- [ ] Always shown: `host:port` and `dbN`, the key list or the open value, error and warning flashes (MIN-2).
- [ ] Shown only when unusual: `replica` (not `master`), `RO`, `stale`, and the command bar, which appears only after a write or an error and only while the flash shows (MIN-3).
- [ ] Hidden: version, key count, memory, clients, the border box, the hint bar and info flashes. `?` still opens help (MIN-4).
- [ ] TTL shows `2h`, or `-` for none, in minimal mode; full mode keeps `7200 (2h)` and `-1 (none)` (MIN-5).
- [ ] The minimal header is one line with the flash at its right end (MIN-6).
- [ ] `--minimal` flag added to the config; `z` added to the keymap table so help lists it (MIN-7).
- [ ] Dialogs, prompts, the command log and help look the same in both modes (MIN-9).
- [ ] A test that `z` toggles without losing the selection, the filter, the scan state (cursor and loaded keys) or the open key, and sends no Redis command (MIN-8).
- [ ] Golden screens at 60x12 and 80x24 in both modes (AC-23), including `replica` + `RO` + a warning flash as in mockup (i).
- [ ] `make check` passes.
