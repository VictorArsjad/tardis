# 13: Stream view and vanished key

**What to build:** Opening a stream shows its entries, view-only, oldest or newest first, paged with `m`. If any open key is deleted or expires, the user gets a flash and returns to the keys list.

**Blocked by:** 10 (String value view and formats)

**Status:** ready-for-agent

- [ ] `XLEN` first, then `XRANGE` (oldest first) or `XREVRANGE` (newest first) with `COUNT`, paged with `m` (VIEW-8, AC-8).
- [ ] No edit shortcuts appear for streams in the hint bar or help.
- [ ] A key that is gone on the next read shows a flash warning and pops back to the keys list (VIEW-12).
- [ ] `make check` passes.
