# 12: List and sorted set value views

**What to build:** Opening a list shows index and item; opening a sorted set shows MEMBER and SCORE. Both read in ranges and page with `m`.

**Blocked by:** 10 (String value view and formats)

**Status:** ready-for-agent

- [ ] `LLEN`/`ZCARD` first, then ranged `LRANGE` / `ZRANGE … WITHSCORES` (VIEW-5, VIEW-7).
- [ ] Pane titles show `LLEN n` / `ZCARD n` and the TTL.
- [ ] Format detection applies to items and members.
- [ ] `make check` passes.
