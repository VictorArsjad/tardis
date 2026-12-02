# 10: String value view and formats

**What to build:** Opening a string key shows its value in the value pane. Small strings are read with `GET`, large ones previewed with `GETRANGE` and paged with `m`. JSON is pretty-printed, binary shows as hex + ASCII, and `f` cycles text → JSON → hex.

**Blocked by:** 08 (Navigation, layout, keymap and help)

**Status:** resolved

- [x] `STRLEN` first; over ~64 KB, `GETRANGE` reads a preview and `m` reads the next range (VIEW-1, VIEW-2, VIEW-3).
- [x] The pane title shows data type, size (`STRLEN n`), TTL (`TTL 7200 (2h)`) and format (VIEW-13).
- [x] Format detection: valid JSON pretty-printed, non-UTF-8 as hex + ASCII, else text; `f` cycles (VIEW-10).
- [x] Formats never change stored bytes (VIEW-11).
- [x] Enter on an unsupported type shows a flash instead of opening (KEYS-7, VIEW-9, AC-9).
- [x] Integration test: a 100 MB string opens and pages without RSS passing the NFR-3 limit (AC-10, string part).
- [x] `make check` passes.
