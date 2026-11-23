# 18: Raw commands

**What to build:** At the `:` prompt the user types any Redis command and sees the reply in a scrollable pane, rendered like redis-cli.

**Blocked by:** 09 (Command prompt and :db)

**Status:** ready-for-agent

- [ ] Non-internal input is sent as a raw command (RAW-1, RAW-4).
- [ ] Replies render redis-cli style: integers, bulk strings, numbered arrays, nil, errors (RAW-3).
- [ ] Replies over 1,000 items are truncated with "truncated at 1,000 items" (RAW-3).
- [ ] Tab completes command names from `COMMAND DOCS` when available (RAW-2).
- [ ] Until ticket 19 lands, every raw command is refused unless it is on a short built-in read-only allowlist, so the trace check stays green.
- [ ] `make check` passes.
