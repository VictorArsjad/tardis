# 11: Hash and set value views

**What to build:** Opening a hash shows FIELD and VALUE columns; opening a set shows its members. Both read with SCAN commands when large and page with `m`.

**Blocked by:** 10 (String value view and formats)

**Status:** resolved

- [x] `HLEN`/`SCARD` first, then `HSCAN`/`SSCAN` with `COUNT 1000`; never `HGETALL`/`SMEMBERS` (bounded reads; the PRD was changed to match, VIEW-4, VIEW-6). Up to 1,000 elements are read to the cursor's end; a larger one opens a ~1,000-element window and `m` replaces it with the next.
- [x] Pane titles show `HLEN n` / `SCARD n` and the TTL.
- [x] Format detection applies to values and members.
- [x] Integration test: a 5M-field hash opens and pages with flat memory (AC-10, hash part).
- [x] `make check` passes.

## Notes

- Known limit (tickets 21/23): a single huge field value or member still arrives whole in one HSCAN/SSCAN reply, since Redis has no partial read of an element. A window keeps and renders at most 4 KB of each element (a cell shows at most 1 KB), so memory and rendering stay bounded; the transfer does not.
- Elements show one per row: JSON compact on one line, text with line breaks as `↵`, binary as inline hex (32 bytes, then `…`). A JSON value over 4 KB is shown as text.
