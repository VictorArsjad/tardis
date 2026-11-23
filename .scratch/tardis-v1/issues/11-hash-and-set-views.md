# 11: Hash and set value views

**What to build:** Opening a hash shows FIELD and VALUE columns; opening a set shows its members. Both read with SCAN commands when large and page with `m`.

**Blocked by:** 10 (String value view and formats)

**Status:** ready-for-agent

- [ ] `HLEN`/`SCARD` first. Small: `HGETALL`/`SMEMBERS`. Over ~1,000 elements: `HSCAN`/`SSCAN` pages with `m` (VIEW-4, VIEW-6).
- [ ] Pane titles show `HLEN n` / `SCARD n` and the TTL.
- [ ] Format detection applies to values and members.
- [ ] Integration test: a 5M-field hash opens and pages with flat memory (AC-10, hash part).
- [ ] `make check` passes.
