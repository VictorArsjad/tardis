# 07: Filter and exact key lookup

**What to build:** `/` opens a filter. The user's text becomes `SCAN MATCH` on the server, visible in the command bar. Typing an exact key name tells the user at once whether it exists.

**Blocked by:** 06 (Keys list)

**Status:** ready-for-agent

- [ ] A pattern with glob characters is sent as is; without them it is wrapped as `*text*` and the command bar shows the wrapped pattern (KEYS-4, AC-6).
- [ ] `type:hash` adds `TYPE hash` to the SCAN (KEYS-6).
- [ ] Text without glob characters first sends `EXISTS <text>`. If it exists, the key is pinned at the top with TYPE and TTL; if not, a flash says "key <text> does not exist (EXISTS → 0)". The wrapped SCAN then runs (KEYS-11).
- [ ] Esc closes the filter; ctrl-r keeps it.
- [ ] Integration test on 1M keys for AC-6b; the command trace shows `EXISTS` before `SCAN`.
- [ ] `make check` passes.
