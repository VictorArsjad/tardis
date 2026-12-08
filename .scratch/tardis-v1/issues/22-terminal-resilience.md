# 22: Terminal resilience

**What to build:** tardis stays readable and usable on limited terminals and flaky networks: no colour, ASCII-only, slow commands, dropped connections.

**Blocked by:** 05 (Header), 08 (Navigation, layout, keymap and help)

**Status:** resolved

- [x] `NO_COLOR` removes colour; without colour, selection uses reverse video (NFR-16, AC-20).
- [x] ASCII-only terminals get ASCII borders and the plain logo.
- [x] A command that hits the 5 s timeout shows a flash; input never blocks (NFR-15).
- [x] On connection loss, show a flash error and retry with backoff; the UI stays usable (NFR-17).
- [x] Golden screens with `NO_COLOR` and ASCII mode.
- [x] `make check` passes.

**Note:** do not reuse ticket 03's rule "no locale variables = ASCII-only" (`internal/version`) for borders. Pods often have no `LANG` set, but `kubectl exec` handles UTF-8, so a missing locale must not force ASCII borders. Choose ASCII borders only for `TERM=dumb`, an explicit non-UTF-8 locale, or similar positive signs, and test a run with no locale variables set.

## Follow-up (not done in this ticket)

ASCII mode is a screen-wide pass today: `theme.Finish` rewrites box, ellipsis and
arrow glyphs after drawing (also inside data, a documented trade-off). Later:
**`theme.Glyphs` at the source** (layout, overlay, msg and the views draw with
the theme's glyphs) and **`Finish` only strips colour and asserts ASCII**, so a
glyph can never be rewritten inside user data and a stray non-ASCII rune is a
test failure, not a silent substitution. Pick it up with ticket 23 or after v1.
