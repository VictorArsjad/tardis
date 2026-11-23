# 05: Header

**What to build:** The header above the border shows which instance the user is on: `host:port`, Redis or Valkey version, role, database, key count, used memory and connected clients. It refreshes about every 5 s. Flash messages appear at its right end.

**Blocked by:** 02 (Regression gate: make check and CI)

**Status:** ready-for-agent

- [ ] Fields from HEAD-1, read with `INFO` and `DBSIZE`.
- [ ] Refresh about every 5 s, sent as `auto` commands; refresh pauses while a dialog is open (HEAD-2).
- [ ] A failed refresh shows a flash warning and keeps the last values, marked stale (HEAD-3).
- [ ] A flash queue shows info for ~3 s and errors for ~6 s at the right end of the header (HELP-5).
- [ ] Missing fields show `-`.
- [ ] Golden screen and model tests; one integration test checks the fields against a real server (AC-4).
- [ ] `make check` passes.
