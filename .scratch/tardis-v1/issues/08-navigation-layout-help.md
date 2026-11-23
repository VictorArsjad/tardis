# 08: Navigation, layout, keymap and help

**What to build:** Enter opens the selected key and Esc goes back. On a terminal 100 columns or wider the keys list and the value pane sit side by side; narrower, one pane at a time. Pane titles in the top border show the breadcrumb. `?` lists every shortcut for the current view with the Redis command behind it, and the hint bar shows the same keys.

**Blocked by:** 06 (Keys list)

**Status:** ready-for-agent

- [ ] A navigation stack drives Enter/Esc and the breadcrumb, e.g. `db0 › user:1042 (hash)` (HELP-4).
- [ ] Split view at ≥ 100 columns, single pane below (AC-19). The focused pane's highlight is bright, the other's dim.
- [ ] One keymap table per view holds key, label, Redis command(s), write flag and required capability. The hint bar and the help screen are both generated from it (HELP-1, HELP-2, AC-18). Later tickets add entries to this table.
- [ ] The hint bar shows only keys valid in the current view (HELP-3).
- [ ] The help screen shows the logo at the top.
- [ ] Until ticket 10 lands, Enter on a key opens a placeholder value pane showing the key's data type and TTL.
- [ ] Golden screens at 80x24 and 120x40 for list, split view and help.
- [ ] `make check` passes.
