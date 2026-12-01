# 22: Terminal resilience

**What to build:** tardis stays readable and usable on limited terminals and flaky networks: no colour, ASCII-only, slow commands, dropped connections.

**Blocked by:** 05 (Header), 08 (Navigation, layout, keymap and help)

**Status:** ready-for-agent

- [ ] `NO_COLOR` removes colour; without colour, selection uses reverse video (NFR-16, AC-20).
- [ ] ASCII-only terminals get ASCII borders and the plain logo.
- [ ] A command that hits the 5 s timeout shows a flash; input never blocks (NFR-15).
- [ ] On connection loss, show a flash error and retry with backoff; the UI stays usable (NFR-17).
- [ ] Golden screens with `NO_COLOR` and ASCII mode.
- [ ] `make check` passes.

**Note:** do not reuse ticket 03's rule "no locale variables = ASCII-only" (`internal/version`) for borders. Pods often have no `LANG` set, but `kubectl exec` handles UTF-8, so a missing locale must not force ASCII borders. Choose ASCII borders only for `TERM=dumb`, an explicit non-UTF-8 locale, or similar positive signs, and test a run with no locale variables set.
