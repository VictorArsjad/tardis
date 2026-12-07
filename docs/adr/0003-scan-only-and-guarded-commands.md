# Browse with SCAN only, and guard dangerous commands

tardis must never be what slows down a production instance. The keyspace is always loaded with incremental `SCAN` (never `KEYS`). Large values are read in pages (`HSCAN`, `SSCAN`, `ZSCAN`, ranged `LRANGE` and `XRANGE`, `GETRANGE` previews) after checking their size. Deletes are sent as `UNLINK`, not `DEL`. At the raw `:` prompt, `KEYS` is refused. `FLUSHDB` and `FLUSHALL` need the database name typed back. Admin commands (`DEBUG`, `SHUTDOWN`, `CONFIG SET`, `MONITOR`, …) are left out of v1.

## Consequences

- A user typing a familiar command may see it rewritten or refused. tardis always shows the command it actually sent in the command bar, so nothing happens silently.
- Managed services (ElastiCache, MemoryDB, Azure, Memorystore) disable some commands. When a command comes back `unknown command`, `NOPERM` or disabled, tardis hides that feature instead of treating it as an error.
- The guard list is expected to change as we learn.
- The value readers never use an unbounded read (`GET`, `HGETALL`, `SMEMBERS`, `LRANGE k 0 -1`), even after a size check says "small": the check and the read are two commands, so another client can grow the key in between. Strings are read with `GETRANGE key 0 65535`, hashes and sets with `HSCAN`/`SSCAN … COUNT 1000`, lists and sorted sets in windows of 1,000. (Added with PRD VIEW-2..7; the raw `:` prompt still follows the guard list above.)
