# 05: Header

**What to build:** The header above the border shows which instance the user is on: `host:port`, Redis or Valkey version, role, database, key count, used memory and connected clients. It refreshes about every 5 s. Flash messages appear in the title of the frame's top border.

**Blocked by:** 02 (Regression gate: make check and CI)

**Status:** resolved

- [x] Fields from HEAD-1, read with `INFO` and `DBSIZE`.
- [x] Refresh about every 5 s, sent as `auto` commands; refresh pauses while a dialog is open (HEAD-2).
- [x] A failed refresh shows a flash warning and keeps the last values, marked stale (HEAD-3).
- [x] A flash queue shows info for ~3 s and errors for ~6 s in the title of the frame's top border, one line cut with `…` (HELP-5).
- [x] Missing fields show `-`.
- [x] Layout (owner-approved): at 24 rows or more the header is 3 lines, two labelled columns on the left and only `(stale)` on row 3 on the right; below 24 rows it stays one line with `(stale)` at its end; `(stale)` stays on screen with a long address; the body height accounts for the header height.
- [x] Golden screen and model tests; one integration test checks the fields against a real server (AC-4).
- [x] `make check` passes.
