# 21: Capability degradation

**What to build:** On managed services that disable commands, tardis hides the features that need them, says so once, and keeps working.

**Blocked by:** 05 (Header), 10 (String value view and formats)

**Status:** resolved

- [x] An `unknown command`, `NOPERM` or disabled-style reply marks the feature unavailable for the session and hides its column, header field or shortcut (CAP-1).
- [x] One flash per feature, e.g. "MEMORY USAGE not available on this instance; size column hidden" (CAP-2).
- [x] Never crashes; missing header fields show `-` (CAP-3).
- [x] The help screen marks hidden features "unavailable here" with the reason (CAP-4).
- [x] If `SCAN` is refused, an error screen shows the reason (CAP-5).
- [x] If a size command fails, only a bounded range is read (CAP-6).
- [x] Integration test with a user created by `ACL SETUSER` without `MEMORY`/`CONFIG` rights (AC-16).
- [x] `make check` passes.
