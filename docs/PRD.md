# tardis v1: Product Requirements

Status: draft. Vocabulary follows [GLOSSARY.md](../GLOSSARY.md). Design decisions: [ADR-0001](adr/0001-bubble-tea-over-tview.md) (Bubble Tea), [ADR-0002](adr/0002-standalone-only-v1.md) (standalone only), [ADR-0003](adr/0003-scan-only-and-guarded-commands.md) (SCAN only, guarded commands).

## 1. Summary & vision

**Elevator pitch.** tardis is a Redis terminal UI inspired by k9s, the Kubernetes terminal UI: one small binary you can drop into any pod or server, then browse, inspect and fix Redis data with shortcuts instead of memorised commands. It shows the Redis command behind every action, so you get the job done and learn Redis while you work.

tardis (Terminal Access for Remote DIctionary Server) is a lightweight Go terminal UI for Redis. It is an alternative to `redis-cli`, inspired by k9s: shortcuts replace memorised commands, and the screen always shows what is going on.

**Problem.** `redis-cli` assumes you already know the commands. People who are new to Redis, or who want a faster way to inspect and fix data, end up copying commands from search results and guessing what they do. Running a GUI is not an option inside a Kubernetes pod.

**Principles**

1. **Don't keep users dumb.** tardis does not hide Redis behind friendly labels. It shows `TTL 7200 (2h)`, never "Expires in 2 hours". Users should finish their work and learn Redis concepts while doing it.
2. **Transparency is teaching.** Every action shows the exact Redis command it sent (command bar, command log, help screen).
3. **Never be the slow thing.** SCAN only, paged reads, guarded commands ([ADR-0003](adr/0003-scan-only-and-guarded-commands.md)).
4. **Small enough for a pod.** One static binary, tiny memory, works with `TERM` unset ([ADR-0001](adr/0001-bubble-tea-over-tview.md)).

## 2. Users & primary jobs

**Primary:** a developer or SRE who knows Redis a little and wants to inspect and debug faster. **Secondary:** newcomers learning Redis.

| # | Story |
|---|-------|
| U1 | As an SRE, I find out why a session key expired: I filter `session:*`, open the key, and read its TTL and value without typing a command. |
| U2 | As a developer, I fix a bad hash field inside a pod without remembering `HSET` syntax: I open the key, press `e` on the field, and confirm. |
| U3 | As a developer, I check how many keys a prefix has and which are about to expire, using filter and the TTL column. |
| U4 | As a newcomer, I press `?` and see which Redis command each shortcut sends, so I can learn `HSCAN`, `ZADD`, `UNLINK`. |
| U5 | As an SRE on a production instance, I start with `--readonly` so I cannot change data by accident. |
| U6 | As a developer, I check whether a specific key exists and inspect its value: I type the exact key name in `/` and see at once whether it exists, then open it. |

## 3. Goals / non-goals

**Goals (v1)**

- Browse and filter a standalone instance, view and edit the five core data types, manage TTL.
- Show the Redis command behind every action.
- Run in a minimal pod: small binary, low memory, no terminfo.
- Be safe by default: confirmations, guarded commands, read-only mode.

**Non-goals (v1)**: see [Roadmap](#10-roadmap). In short: Cluster and Sentinel, key tree, built-in SSH tunnel, slowlog / client list / MONITOR views, stream editing, RedisJSON viewer, pub/sub, decompression, skins, config file and saved profiles, remappable keys, clipboard beyond OSC52.

## 4. Functional requirements

Priority: all requirements are v1 unless marked otherwise.

### 4.1 Connection (CONN)

- **CONN-1** Connect to a standalone instance, including managed single-node and primary/replica endpoints ([ADR-0002](adr/0002-standalone-only-v1.md)).
- **CONN-2** Accept redis-cli-compatible flags: `-h` host, `-p` port, `-a` password, `--user` ACL user, `-n` database, `--tls`, plus `--cacert <file>` for a custom CA and `--insecure` to skip certificate verification.
- **CONN-3** Accept a `redis://` or `rediss://` URL as a positional argument. `rediss://` implies TLS. Flags override URL parts.
- **CONN-4** Read env vars `REDIS_URL` and `REDISCLI_AUTH`. Precedence, highest first: flags, positional URL, `REDIS_URL`, defaults (`127.0.0.1:6379`, db0). `REDISCLI_AUTH` supplies the password when none is given.
- **CONN-5** Support password-only auth and ACL user + password auth.
- **CONN-6** Switch database with `:db <n>` (issues `SELECT n`). The header and keyspace update.
- **CONN-7** There is no config file and no saved profiles.
- **CONN-8** If the instance reports `cluster_enabled:1` (INFO) or replies `MOVED`, show a clear full-screen message: "This is a Redis Cluster node. Cluster is not supported in v1." Do not show a partial keyspace. Exit on any key.
- **CONN-9** On connection failure (refused, timeout, auth, TLS) print a one-line error and exit non-zero. Do not start the UI.
- **CONN-10** `--readonly` starts in read-only mode (see 4.9). `--minimal` starts in minimal mode (see 4.11). `--version` prints the logo and version.
- **CONN-11** A password given with `-a` triggers a warning on stderr that it is visible in the process list, like redis-cli. Prefer `REDISCLI_AUTH`.

### 4.2 Header (HEAD)

- **HEAD-1** A header block above the main view shows: `host:port`, Redis or Valkey version, role (master/replica), current database, key count (DBSIZE), used memory, connected clients, and the read-only padlock. At 24 rows or more it is 3 lines: two labelled columns, aligned (`Server` / `Version` / `Role`, then `Keys` / `Memory` / `Clients`), and a right column that holds only `(stale)` (HEAD-3) on its row 3. Missing values show `-`. Below 24 rows the header is one line with the same fields and `(stale)` at its end; the minimal-mode ticket replaces that fallback. Flash messages are not in the header: they show in the top border (HELP-5).
- **HEAD-2** The header refreshes about every 5 s using `INFO` and `DBSIZE`. Refresh pauses while a dialog is open.
- **HEAD-3** A failed refresh shows a flash warning and keeps the last values, marked `(stale)`. `(stale)` is drawn in the header (row 3 of the right column, or the end of the one-line header), and the warning shows in the top border (HELP-5), so both are visible together.
- **HEAD-4** The padlock (🔒 or `[RO]` when the terminal cannot render it) is visible only in read-only mode.

### 4.3 Keyspace (KEYS)

- **KEYS-1** The keys list is a flat list (no tree in v1) with columns KEY, TYPE, TTL.
- **KEYS-2** Load with `SCAN` (COUNT 200 or similar), never `KEYS` ([ADR-0003](adr/0003-scan-only-and-guarded-commands.md)). Show the first page fast and load more with `m`.
- **KEYS-3** TYPE and TTL for the visible keys come from pipelined `TYPE` and `TTL`, not one round trip each.
- **KEYS-4** `/` opens a filter. The filter becomes `SCAN MATCH <pattern>` on the server. A pattern with no glob characters is wrapped as `*text*` and the command bar shows the wrapped pattern.
- **KEYS-5** The TTL column shows Redis terms with a hint: `-1`, `7200 (2h)`. A TTL of `-1` is shown as `-1 (none)`.
- **KEYS-6** Use `SCAN ... TYPE <t>` when the user filters by type (`/` then `type:hash`) on Redis 6.0+.
- **KEYS-7** Enter opens the key in the value view. Keys of an unsupported type are listed with the label "unsupported type" and Enter shows a flash message instead of opening.
- **KEYS-8** `ctrl-r` restarts the SCAN from cursor 0 and keeps the current filter.
- **KEYS-9** The list holds at most 10,000 keys in memory. Past that, a flash warning says "list capped, narrow your filter".
- **KEYS-11** Exact key lookup (U6): when the filter has no glob characters, tardis first sends `EXISTS <text>`. If the key exists it is pinned at the top of the list, with TYPE and TTL. If not, a flash says "key <text> does not exist (EXISTS → 0)". The `*text*` SCAN from KEYS-4 then runs as usual for partial matches. This answers "does this key exist?" in one round trip, even on a huge keyspace where SCAN would take many pages.
- **KEYS-10** Key names that are not valid UTF-8 are shown escaped (`\xNN`) and remain selectable.
- **KEYS-12** While a SCAN page is loading, the top border shows `scanning…` after the database title and before the flash.

### 4.4 Value view (VIEW)

- **VIEW-1** Before reading, check size: `STRLEN`, `HLEN`, `LLEN`, `SCARD`, `ZCARD`, `XLEN`. The header of the value pane shows the data type, size and TTL.
- **VIEW-2** Paging thresholds: a collection of more than about 1,000 elements or a string over about 64 KB is paged. Memory use does not grow with value size. Small reads are bounded too: the size check and the read are two commands, so a key that grows in between never makes tardis read more than one page. No value reader uses an unbounded read (`GET`, `HGETALL`, `SMEMBERS`, `LRANGE k 0 -1`, `ZRANGE k 0 -1`), even when the size check says "small".
- **VIEW-3** **String:** always read with `GETRANGE key 0 65535`, never `GET`. A value up to 64 KB arrives whole; for a larger one the range is a preview and `m` reads the next range.
- **VIEW-4** **Hash:** two columns FIELD, VALUE, read with `HSCAN key cursor COUNT 1000`, never `HGETALL`. A small hash (about 1,000 fields or fewer per `HLEN`) is scanned to the end, stopping at 1,000 fields; a larger one pages with `m`.
- **VIEW-5** **List:** index and item, read with `LRANGE key 0 999` windows (then `1000 1999`, …), never `0 -1`.
- **VIEW-6** **Set:** members, read with `SSCAN key cursor COUNT 1000`, never `SMEMBERS`. A small set (about 1,000 members or fewer per `SCARD`) is scanned to the end, stopping at 1,000 members; a larger one pages with `m`.
- **VIEW-7** **Sorted set:** columns MEMBER, SCORE, read with `ZRANGE key 0 999 WITHSCORES` windows (then `1000 1999`, …), never `0 -1`; or `ZSCAN`.
- **VIEW-8** **Stream (view-only):** `XLEN` first, then `XRANGE` (oldest first) or `XREVRANGE` (newest first) with `COUNT`, paged with `m`. `o` toggles the order (oldest first is the default) and reads again from the start. Edit shortcuts are hidden for streams.
- **VIEW-9** **Unsupported type:** never opened (see KEYS-7).
- **VIEW-10** Format auto-detection: valid JSON is pretty-printed, binary or non-UTF-8 is shown as hex + ASCII, anything else is text. `f` cycles text → JSON → hex. The value pane header shows the current format.
- **VIEW-11** Formats are view-only. tardis never re-encodes a value on save: edits send the bytes the user typed, and unchanged values are never rewritten.
- **VIEW-12** If a key is deleted or expires while open, show a flash warning and go back to the keys list.
- **VIEW-13** TTL is shown on every key as `TTL 7200 (2h)`; `TTL -1 (none)` for no TTL.

### 4.5 Editing (EDIT)

All writes are hidden in read-only mode (READ-1) and use a confirmation (EDIT-1) unless noted.

- **EDIT-1** Every write shows a confirmation dialog with the exact command, for example `UNLINK user:1042 ? [y/N]`. Default is No. `y` confirms; `n`, Enter or Esc cancels. One exception to "the exact command": a value argument of an edit write (`SET`, `HSET`) longer than 200 runes is shown cut, followed by `…(N bytes)`; the command sent always carries the full value.
- **EDIT-2** **Delete a key** (`d` in keys list): `UNLINK key`.
- **EDIT-3** **Delete an element** (`d` in value view): `HDEL`, `LREM`, `SREM`, `ZREM`. For a list, the exact selected index is removed with two commands shown together in one dialog: `LSET key <idx> <tombstone>` then `LREM key 1 <tombstone>`, where the tombstone is a unique random value. (A plain `LREM key 1 value` would remove the first match, not necessarily the selected item.)
- **EDIT-4** **Edit** (`e`): string → `SET key value KEEPTTL`; hash field → `HSET`; list item → `LSET`; sorted-set score → `ZADD key XX`; set member is removed and added, shown as two commands in one dialog.
- **EDIT-5** **Add** (`a`): in the keys list, prompt for key name, data type, then value (string `SET key value NX`, others via the type's first element); in a value view, add an element: `HSET`, `RPUSH`, `SADD`, `ZADD`.
- **EDIT-6** **TTL** (`t`): prompt for seconds and send `EXPIRE key n`; an empty or `-1` input sends `PERSIST key` (remove TTL). `p` is a direct shortcut for `PERSIST`.
- **EDIT-7** **Rename** (`r`): `RENAMENX old new`. If the new name exists, tell the user, and offer `RENAME` with an overwrite confirmation that states data will be lost.
- **EDIT-8** **Copy key name** (`y`): copy to the clipboard with OSC52 and flash "copied".
- **EDIT-9** Multi-line values are edited in a built-in text area (no `$EDITOR` in v1). `ctrl-s` saves, Esc cancels. The saved bytes are the typed bytes; a pasted lone CR is stored as LF (CRLF is kept), for terminals that send CR for a line break.
- **EDIT-10** An edit of a JSON-formatted value validates JSON before the dialog and warns (not blocks) if invalid.
- **EDIT-11** After a successful write, refresh the affected key and the header key count.

### 4.6 Raw command & guards (RAW)

- **RAW-1** `:` opens the raw command prompt. The reply appears in a scrollable pane. Esc closes it.
- **RAW-2** The prompt keeps history for the session (up/down) and tab-completes command names from `COMMAND DOCS` when available.
- **RAW-3** Replies are rendered in redis-cli style (integers, bulk strings, arrays numbered, nil, errors). Large replies are truncated with a note: "truncated at 1,000 items".
- **RAW-4** Internal commands start with a word reserved for tardis: `:db <n>`, `:q`. Everything else is sent to Redis as a raw command.
- **RAW-5** Guarded commands follow [ADR-0003](adr/0003-scan-only-and-guarded-commands.md). The guard list is expected to change.

| Command | Behaviour |
|---------|-----------|
| `KEYS` | Refused. Message suggests `SCAN 0 MATCH <pattern>` or `/`. |
| `DEL k...` | Rewritten to `UNLINK k...`. The rewritten command is shown in the command bar and the confirmation dialog. |
| `FLUSHDB`, `FLUSHALL` | Blocked until the user types the database name (e.g. `db0`) back. `FLUSHALL` asks for `all`. |
| `HGETALL`, `SMEMBERS`, `LRANGE k 0 -1`, `ZRANGE k 0 -1`, `XRANGE k - +`, `GET` | Size is checked first (`HLEN` etc.). Over the paging threshold, a confirmation shows the size and offers to open the key in the paged value view instead. |
| `DEBUG`, `SHUTDOWN`, `CONFIG SET`, `CONFIG REWRITE`, `MONITOR`, `SAVE`, `REPLICAOF`/`SLAVEOF`, `CLUSTER` writes, `ACL` writes, `CLIENT KILL`, `CLIENT PAUSE` | Excluded in v1. Refused with "not available in tardis v1". |

- **RAW-6** Any raw command that changes data (write) goes through the same confirmation as EDIT-1.
- **RAW-7** Write raw commands are refused in read-only mode (READ-2).
- **RAW-8** How tardis decides if a command is a write: it uses `COMMAND INFO` flags (`write`) when available, and falls back to a built-in list of write commands otherwise. Unknown commands are treated as writes.
- **RAW-9** Blocking commands (`BLPOP`, `BRPOP`, `XREAD BLOCK`, ...) are refused in v1 to keep the UI responsive.

### 4.7 Command bar & log (CMD)

- **CMD-1** The command bar is always visible at the bottom. It shows the last command, ✓ or ✗, item count, and latency (e.g. `HSCAN user:1042 0 COUNT 200   ✓ 34 items  1.2ms`).
- **CMD-2** `L` opens the command log: every command sent this session, oldest at top, with time, command, ✓/✗, items, latency.
- **CMD-3** The log includes tardis's own background commands (header refresh) and marks them as `auto`. `a` in the log toggles hiding auto commands.
- **CMD-4** The log is kept in memory only, capped at 5,000 entries. Argument values over 128 bytes are shortened in the display.
- **CMD-5** `y` in the log copies the selected command.
- **CMD-6** Passwords (`AUTH`) are never written to the log.

### 4.8 Help (HELP)

- **HELP-1** `?` opens help as a modal: a bordered box centred over the current view, which stays visible (dimmed) around it. It lists, for the current view, every shortcut, what it does, and the Redis command behind it. Esc or `?` closes it and returns to the same spot. When the list is taller than the box, `j`/`k` scroll it. On a terminal too small for the box, the modal fills the screen.
- **HELP-2** The help screen and the hint bar are generated from the same key definitions, so they cannot disagree.
- **HELP-3** The hint bar (second-to-last line) shows only keys that are valid in the current view and mode. Write keys do not appear in read-only mode.
- **HELP-4** The title and breadcrumb come from the navigation stack, e.g. `db0 › user:1042 (hash)`.
- **HELP-5** Flash messages (info, warn, error) appear in the title of the frame's top border, after the database title (`╭─ db0 ── ⚠ INFO: LOADING dataset ───╮`), for about 3 s (errors 6 s). A flash is one line, with a level icon (`ℹ` `⚠` `✗`), and is cut with `…` to fit the border. Errors are red and warnings yellow. In minimal mode see MIN-6.

### 4.9 Read-only mode (READ)

- **READ-1** In read-only mode, all write shortcuts (`d e a t p r`) are hidden from the hint bar and help, and do nothing if pressed (flash "read-only mode").
- **READ-2** Raw commands that change data are refused with a message.
- **READ-3** The header shows a padlock (HEAD-4).
- **READ-4** Enable with `--readonly`. v1 has no key to toggle it at runtime, so users cannot leave it by accident.
- **READ-5** If the connected user is a replica (`role:slave`, `replica-read-only yes`), tardis stays in normal mode but writes will return `READONLY`; that error shows as a flash message.

### 4.10 Capability degradation (CAP)

Managed services disable commands. ElastiCache Serverless blocks `MEMORY USAGE`, `OBJECT ENCODING`, `CLIENT LIST`, `SLOWLOG`, `CONFIG`; Azure and Memorystore block `CONFIG` and others.

- **CAP-1** On `unknown command`, `NOPERM`, or a "disabled" style error, tardis hides the dependent feature (a column, header field, or shortcut) for the rest of the session.
- **CAP-2** It shows a flash warning once: e.g. "MEMORY USAGE not available on this instance; size column hidden".
- **CAP-3** It never crashes or exits because of a disabled command. Missing header fields show `-`.
- **CAP-4** The help screen marks hidden features as "unavailable here" with the reason.
- **CAP-5** Core browsing needs only `SCAN`, `TYPE`, `TTL`, `GET`-family reads and `SELECT`. If `SCAN` itself is refused, show an error screen with the reason.
- **CAP-6** Size checks fall back: if `STRLEN`-like commands fail, read a bounded range only.

### 4.11 Minimal mode (MIN)

For small terminals (a split `tmux` pane, a short `kubectl exec` window) where the full screen leaves too few rows for data. Minimal mode, also called zen mode, keeps only what the user needs. The full-mode requirements above still apply unless a MIN requirement says otherwise.

- **MIN-1** Rule: tardis shows something in minimal mode only if the user needs it to (1) know *where* they are, (2) do the task, or (3) notice something is wrong. Things that matter only sometimes show only when unusual.
- **MIN-2** Always shown: `host:port` and `dbN`; the key list, or the open value; error and warning flashes.
- **MIN-3** Shown only when unusual: `replica` (when the role is replica; master is not shown), `RO` (read-only mode, in place of the padlock), `stale` (HEAD-3), and the command bar. The command bar appears only after a write or an error, and only for as long as the flash shows.
- **MIN-4** Hidden: Redis or Valkey version, key count, used memory, connected clients, the border box, the hint bar, and info flashes. `?` still opens help.
- **MIN-5** TTL shows the short form only: `2h`, or `-` for no TTL. Full mode keeps `7200 (2h)` and `-1 (none)` (KEYS-5, VIEW-13). The command log, help and dialogs are unchanged, so Redis terms stay visible where the user is learning.
- **MIN-6** Header: one line. It holds `host:port`, `dbN`, the unusual items from MIN-3, and the flash at the right end. Full mode keeps the multi-line header from HEAD.
- **MIN-7** `z` toggles minimal mode while running. `--minimal` starts in it. It starts on automatically when the terminal has fewer than 24 rows. An explicit `--minimal` or `z` wins over the automatic choice.
- **MIN-8** Toggling sends no Redis command and keeps the selection, the filter, the scan state (cursor and loaded keys), the open key and the scroll position.
- **MIN-9** Dialogs, the `:` prompt, the `/` filter prompt, the command log and the help screen look the same in both modes. Prompts show on the bottom line, as in full mode.

## 5. Keybindings

Fixed in v1 (not remappable). Keys are consistent across views: the same letter does the same thing everywhere it applies.

| Key | Where | Action | Redis command(s) sent |
|-----|-------|--------|-----------------------|
| `j` / `k`, ↓ / ↑ | all lists | Move selection | none |
| `g` / `G` | all lists | Jump to top / bottom | none |
| Enter | keys list | Open key | `TYPE`, size command, read command (see VIEW) |
| Esc | any non-root | Back / close dialog | none |
| `/` | keys list | Filter keys | `SCAN 0 MATCH <p> COUNT n [TYPE t]` |
| `:` | any | Raw command prompt | the typed command |
| `:db <n>` | any | Switch database | `SELECT n` |
| `?` | any | Help | none |
| `d` | keys list | Delete key | `UNLINK key` |
| `d` | value view | Delete element | `HDEL` / `LREM` / `SREM` / `ZREM` |
| `e` | value view | Edit string, or selected element | `SET … KEEPTTL` / `HSET` / `LSET` / `ZADD … XX` |
| `a` | keys list | Add key | `SET … NX` / `HSET` / `RPUSH` / `SADD` / `ZADD` |
| `a` | value view | Add element | `HSET` / `RPUSH` / `SADD` / `ZADD` |
| `t` | keys list, value view | Set TTL (empty = remove) | `EXPIRE key n` / `PERSIST key` |
| `p` | keys list, value view | Persist (remove TTL) | `PERSIST key` |
| `r` | keys list, value view | Rename | `RENAMENX old new` (`RENAME` only after overwrite confirmation) |
| `y` | keys list, value view, log | Copy key name / command (OSC52) | none |
| `f` | value view | Cycle format: text → JSON → hex | none |
| `o` | value view (streams) | Toggle order: oldest / newest first | `XRANGE` / `XREVRANGE` |
| `m` | keys list, value view | Load more (next SCAN page or range) | `SCAN`, `HSCAN`, `SSCAN`, `ZSCAN`, `LRANGE`, `GETRANGE`, `XRANGE`, `XREVRANGE` |
| `L` | any | Open command log | none |
| `z` | keys list, value view | Toggle minimal mode (zen) | none |
| ctrl-r | any | Refresh (restart SCAN / re-read value) | `SCAN 0 …` / read command |
| `:q`, ctrl-c | any | Quit. Bare `q` does nothing, as in k9s, so a stray keypress can't end the session. Esc closes panes. | none |

Database switching is done with `:db <n>`, not a dedicated key, so the command is visible and teaches `SELECT`.

## 6. UI

Mockups are illustrative. Widths are about 100 columns or less.

**Frame** (k9s style): the border frames only the data, the keys list and the value. The header with instance info (3 lines, or 1 below 24 rows) sits above the border. The hint bar and command bar sit below it. Pane titles (breadcrumb, data type, size, TTL, format), `scanning…` while a SCAN page is loading (KEYS-12) and the current flash message (HELP-5) are written into the top border.

**Selection** is a full-width highlighted row (a background colour, or reverse video without colour), not a pointer arrow. In the mockups, `░` marks the highlighted row. In the split view the focused pane's highlight is bright and the other pane's highlight is dim, so you can tell which pane the keys act on.

### (a) Wide split layout, keys list + hash value (≥ ~100 columns)

```
 Server:  127.0.0.1:6379 db0    Keys:    18,402
 Version: Redis 7.2.4           Memory:  41.2M
 Role:    master                Clients: 12
╭─ KEYS  db0 › user:* ──────────┬─ user:1042  hash  HLEN 4  TTL 7200 (2h)  fmt text ─ ℹ copied ────╮
│ KEY              TYPE   TTL   │ FIELD          VALUE                                             │
│ session:9a1f     string 3412  │ name           Ana Lopez                                         │
│░user:1042░░░░░░░░hash░░░7200░░│░email░░░░░░░░░░ana@example.com░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░│
│ user:1043        hash   -1    │ plan           pro                                               │
│ user:1044        hash   -1    │ last_login     1731974400                                        │
│ cart:77          list   86400 │                                                                  │
│ leaderboard      zset   -1    │                                                                  │
│ events           stream -1    │                                                                  │
╰───────────────────────────────┴──────────────────────────────────────────────────────────────────╯
 j/k move  Enter open  / filter  : command  e edit  d delete  t ttl  ? help  :q quit
 HSCAN user:1042 0 COUNT 200   ✓ 4 items  1.2ms
```

Reasoning: keys left and value right avoids a screen switch when comparing keys, as in k9s. Header and title keep Redis terms (`HLEN`, `TTL`) so the screen teaches while it informs.

Before the first Enter, the right pane is titled `VALUE` and shows only "Enter opens the selected key". The layout stays the same before and after opening, and moving the selection sends no Redis command.

### (b) Narrow single-pane keys list (< ~100 columns)

```
 Server:  127.0.0.1:6379 db0 🔒    Keys:    18,402
 Version: Redis 7.2.4              Memory:  41.2M
 Role:    master                   Clients: 12      (stale)
╭─ KEYS  db0 ── ⚠ INFO: LOADING dataset ───────────────────────╮
│ KEY                          TYPE        TTL                 │
│ session:9a1f                 string      3412                │
│░user:1042░░░░░░░░░░░░░░░░░░░░hash░░░░░░░░7200░░░░░░░░░░░░░░░░│
│ user:1043                    hash        -1                  │
│ cart:77                      list        86400               │
│ events                       stream      -1                  │
╰──────────────────────────────────────────────────────────────╯
 Enter open  / filter  : cmd  ? help
 SCAN 0 COUNT 200  ✓ 200 items  3ms
```

Reasoning: small terminals (a split `tmux` pane, a phone SSH client) cannot fit two panes. Enter drills in and Esc goes back, so the same navigation stack serves both layouts.

### (c) Value view of a JSON string with format indicator

```
 Server:  127.0.0.1:6379 db0    Keys:    18,402
 Version: Redis 7.2.4           Memory:  41.2M
 Role:    master                Clients: 12
╭─ db0 › session:9a1f  string  STRLEN 212  TTL 3412 (56m)  fmt JSON (f: text/hex) ─────────────────╮
│ {                                                                                                │
│   "user_id": 1042,                                                                               │
│   "roles": ["admin", "billing"],                                                                 │
│   "csrf": "b7f3...",                                                                             │
│   "created": "2024-11-18T09:12:00Z"                                                              │
│ }                                                                                                │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
 e edit  d delete  t ttl  p persist  r rename  f format  y copy  Esc back
 GET session:9a1f   ✓ 1 item  0.9ms
```

Reasoning: JSON is pretty-printed for reading but the stored bytes are untouched. The format name sits in the pane title so users know the view is not the data itself.

### (d) Confirm dialog for UNLINK

```
┌─ db0 › user:* ─────────────────────────────────────────┐
│ KEY                      TYPE   TTL                    │
│   ┌─ Confirm write ──────────────────────────────┐     │
│   │                                              │     │
│   │   UNLINK user:1042 ?  [y/N]                  │     │
│   │                                              │     │
│   │   y confirm    n / Esc cancel                │     │
│   └──────────────────────────────────────────────┘     │
└────────────────────────────────────────────────────────┘
```

Reasoning: the dialog contains the exact command, so users see what will run and learn that deletes are `UNLINK`. Default is No so a stray Enter does nothing.

### (e) `:` raw command, reply, and a guarded KEYS refusal

```
┌─ raw command ─────────────────────────────────────────────────────────────────────┐
│ : HGETALL user:1042                                                               │
│ 1) "name"          2) "Ana Lopez"                                                 │
│ 3) "email"         4) "ana@example.com"                                           │
│ 5) "plan"          6) "pro"                                                       │
│                                                                                   │
│ : KEYS user:*                                                                     │
│ ✗ KEYS refused: it blocks the instance while it scans every key.                  │
│   Try:  SCAN 0 MATCH user:* COUNT 200      or press / in the keys list            │
├───────────────────────────────────────────────────────────────────────────────────┤
│ HGETALL user:1042   ✓ 6 items  1.1ms                                              │
└───────────────────────────────────────────────────────────────────────────────────┘
```

Reasoning: a refusal explains why and offers the safe replacement, so the guard teaches instead of just blocking. Replies use redis-cli style, which users already know from docs.

### (f) Help modal with shortcut → command

The keys list stays visible and dimmed around the box. The whole screen behind the box is dimmed (header, frame, hint bar, command bar); with `NO_COLOR` nothing is dimmed.

```
 127.0.0.1:6379  db0  Redis 7.4.1  master  keys 42  mem 1.00M  clients 3
╭─ db0 ────────────────────────────────────────────────────────────────────────────╮
│ KEY   ┌─ Help: keys list ──────────────────────────────────────────────────┐     │
│ sessi │ KEY      ACTION               REDIS COMMAND                        │     │
│ user: │ Enter    open key             TYPE, HLEN/LLEN/…, HSCAN/LRANGE/…    │     │
│ user: │ /        filter               SCAN 0 MATCH <pattern> COUNT 200     │     │
│ queue │ m        load more            SCAN <cursor> …                      │     │
│ tags: │ d        delete key           UNLINK key                           │     │
│ leade │ t        set TTL              EXPIRE key seconds                   │     │
│ event │ p        persist              PERSIST key                          │     │
│ visit │ r        rename               RENAMENX old new                     │     │
│ item: │ a        add key              SET key value NX (and type adds)     │     │
│ item: │ :        raw command          the command you type                 │     │
│ item: │ :db 3    switch database      SELECT 3                             │     │
│ item: │ L        command log          (none)                               │     │
│ item: │ (MEMORY USAGE unavailable here: size column hidden)                │     │
│ item: │ j/k scroll   Esc close                                             │     │
│ item: └────────────────────────────────────────────────────────────────────┘     │
╰──────────────────────────────────────────────────────────────────────────────────╯
 j/k move  Enter open  / filter  : command  ? help  :q quit
```

Reasoning: this is the main teaching surface: shortcut, then the Redis command next to it. It is generated from the same data as the hint bar (HELP-2), so it is never out of date. It is a modal, not a separate screen, so the user keeps their place in the list and sees which view the shortcuts belong to. In minimal mode it is the only place shortcuts show, since the hint bar is hidden.

### (g) Command log

```
┌─ Command log (session) ───────────────────────────────────────────────────────────┐
│ TIME      COMMAND                              ST   ITEMS   LATENCY               │
│ 10:41:02  INFO                                 ✓    -       0.8ms   auto          │
│ 10:41:02  SCAN 0 COUNT 200                     ✓    200     3.1ms                 │
│ 10:41:09  TYPE user:1042                       ✓    1       0.6ms                 │
│ 10:41:09  HLEN user:1042                       ✓    1       0.6ms                 │
│ 10:41:09  HSCAN user:1042 0 COUNT 200          ✓    4       1.2ms                 │
│ 10:41:30  UNLINK user:1043                     ✓    1       0.7ms                 │
│ 10:41:44  KEYS user:*                          ✗    -       refused               │
│ a hide auto   y copy command   Esc close                                          │
└───────────────────────────────────────────────────────────────────────────────────┘
```

Reasoning: the log is a full audit of what tardis did to the instance, useful for trust and for copying commands into scripts. Refused commands are kept so the user can see what was blocked.

### (h) Logo for `--version` and the connecting screen

```
████████╗ █████╗ ██████╗ ██████╗ ██╗███████╗
╚══██╔══╝██╔══██╗██╔══██╗██╔══██╗██║██╔════╝
   ██║   ███████║██████╔╝██║  ██║██║███████╗
   ██║   ██╔══██║██╔══██╗██║  ██║██║╚════██║
   ██║   ██║  ██║██║  ██║██████╔╝██║███████║
   ╚═╝   ╚═╝  ╚═╝╚═╝  ╚═╝╚═════╝ ╚═╝╚══════╝
Terminal Access for Remote DIctionary Server
v1.0.0  connecting to 127.0.0.1:6379 …
```

Reasoning: shown by `tardis --version` and while the first connection is made, then replaced by the main view. Optional branding; plain text, so it costs nothing in binary size. It needs Unicode block characters. When the terminal is ASCII-only (e.g. `TERM=dumb`, a non-UTF-8 locale), tardis prints the plain line `tardis v1.0.0` instead.

### (i) Minimal mode at 60x12

```
 127.0.0.1:6379 db0  replica  RO        ⚠ list capped
 KEY                               TYPE     TTL
▌session:abc123                    string   2h
 user:1                            hash     -
```

Reasoning: no border, no hint bar, no command bar, no version or counters. What is left is where you are (`host:port db0`), the data, and the unusual things: this is a replica, it is read-only, and the list was capped. `▌` marks the selected row, which is also highlighted as in full mode. TTL is the short form here only (MIN-5).

## 7. Non-functional requirements

**Footprint** (checked in M0 and in CI)

- **NFR-1** Single static binary, `CGO_ENABLED=0`, no runtime dependencies, for linux and darwin on amd64 and arm64.
- **NFR-2** Binary size ≤ ~15 MB.
- **NFR-3** Idle RSS ≤ ~30 MB; about 0% CPU when idle (no timers other than the ~5 s header refresh).
- **NFR-4** Memory stays flat regardless of keyspace or value size. Everything is paged (KEYS-9, VIEW-2).
- **NFR-5** Starts and renders with `TERM` unset or `dumb` inside `kubectl exec`, with no terminfo files. Without colour or a TTY size it falls back to 80x24.
- **NFR-6** No UPX compression for the in-pod artifact (it raises RSS).
- **NFR-7** Stack: Go 1.26+, Bubble Tea v2, bubbles v2, lipgloss v2, go-redis v9.

**Compatibility**

- **NFR-8** Redis 6.0+ and Valkey 7.2+/8. Redis 6.0 is the minimum because of ACL, TLS and `SCAN TYPE`.
- **NFR-9** Works with managed services (ElastiCache, MemoryDB, Azure Cache, Memorystore) through CAP.

**Safety**

- **NFR-10** tardis never sends `KEYS`, `DEL` (always `UNLINK`), `HGETALL`/`SMEMBERS`/`LRANGE 0 -1` on a collection over the paging threshold, or any admin command in the excluded list.
- **NFR-11** No telemetry and no network traffic other than to the configured instance.
- **NFR-12** Credentials are not written to disk, logs or the command log.

**Performance and UX**

- **NFR-13** First page of the keys list renders in < 200 ms on a LAN against a 1M-key instance.
- **NFR-14** Opening a key renders in < 200 ms for values under the paging threshold.
- **NFR-15** Keyboard input is never blocked by I/O: every Redis call runs as a Bubble Tea command with a timeout (default 5 s, flash on timeout).
- **NFR-16** One built-in dark-friendly theme. `NO_COLOR` is respected. On terminals without colour, selection uses reverse video and ASCII borders.
- **NFR-17** Reconnect: on connection loss show a flash error and retry with backoff; the UI stays usable.

## 8. Acceptance criteria for v1

- [ ] AC-1 `tardis -h host -p 6379 -a pw --user u -n 2 --tls --cacert ca.pem` connects, and the header shows db2 (CONN-2).
- [ ] AC-2 `tardis rediss://user:pw@host:6380/1` and `REDIS_URL` connect the same way, and flags override them (CONN-3, CONN-4).
- [ ] AC-3 Connecting to a Cluster node shows the "not supported in v1" message (CONN-8).
- [ ] AC-4 The header (3 lines at 24 rows or more) shows all fields in HEAD-1 and refreshes about every 5 s.
- [ ] AC-5 With 1M keys, the keys list shows its first page in < 200 ms on a LAN, and `m` loads more without freezing (KEYS-2, NFR-13).
- [ ] AC-6 `/` filtering produces `SCAN MATCH` visible in the command bar (KEYS-4).
- [ ] AC-6b On a 1M-key instance, typing an exact key name in `/` shows within 200 ms whether it exists, and an existing key can be opened at once (KEYS-11).
- [ ] AC-7 Each of string, hash, list, set, sorted set can be viewed, edited, element added and deleted (VIEW-3..7, EDIT-2..5).
- [ ] AC-8 A stream shows `XLEN` and pages with `XRANGE`/`XREVRANGE`; no edit shortcuts appear (VIEW-8).
- [ ] AC-9 A HyperLogLog or module-type key is listed as "unsupported type" and does not open (KEYS-7).
- [ ] AC-10 A 100 MB string and a 5M-element hash open without RSS growing above the NFR-3 limit (VIEW-2, NFR-4).
- [ ] AC-11 JSON auto-detects and pretty-prints; binary shows hex + ASCII; `f` cycles; a saved value is byte-identical to the typed input (VIEW-10, VIEW-11).
- [ ] AC-12 Every write shows a confirmation dialog containing the exact command (a value argument over 200 runes is shown cut with its size, and sent whole) and cancels by default (EDIT-1).
- [ ] AC-13 `:KEYS *` is refused, `:DEL k` runs `UNLINK k` as shown, `:FLUSHDB` needs the database name typed (RAW-5).
- [ ] AC-14 Admin commands in the excluded list are refused (RAW-5).
- [ ] AC-15 With `--readonly`, the padlock shows, write shortcuts are hidden, and `:SET a b` is refused (READ-1..3).
- [ ] AC-16 Against an instance that blocks `MEMORY USAGE`/`CONFIG` (or a test user without those ACLs) tardis shows a flash message, hides the feature, and does not crash (CAP-1..3).
- [ ] AC-17 The command bar shows command, ✓/✗, items and latency after each action; `L` lists the whole session (CMD-1, CMD-2).
- [ ] AC-18 `?` lists each shortcut with its Redis command, and the list matches the hint bar (HELP-1, HELP-2).
- [ ] AC-19 At ≥ 100 columns the split view shows; below it the single-pane stack works with Enter and Esc.
- [ ] AC-20 With `TERM` unset and with `TERM=dumb`, tardis starts and renders inside `kubectl exec`; `NO_COLOR=1` removes colour.
- [ ] AC-21 Binary size ≤ ~15 MB, idle RSS ≤ ~30 MB, idle CPU ~0% on linux/amd64 and darwin/arm64 (NFR-2, NFR-3).
- [ ] AC-22 Integration tests pass against Redis 6.0, 7.x and Valkey 7.2 and 8 in CI.
- [ ] AC-23 At 60x12 (and below 24 rows, or with `--minimal`) tardis starts in minimal mode: no border, hint bar or counters, short TTL, and `replica`, `RO`, `stale` and the command bar only when unusual. `z` toggles it without losing the selection or scan state (MIN-1..9).

## 9. Milestones

| M | Name | Scope | Exit gate |
|---|------|-------|-----------|
| M0 | Spike (gate) | Minimal Bubble Tea v2 app that connects, prints `PING`, renders a box. Measure binary size, idle RSS, startup with `TERM` unset/dumb inside `kubectl exec`. Set up the regression gate from [ADR-0004](adr/0004-regression-test-layers.md): `make check`, the CI workflow with the Redis/Valkey matrix, the command-trace hook, one golden screen. | NFR-2, NFR-3, NFR-5 met and CI green. If not, revisit [ADR-0001](adr/0001-bubble-tea-over-tview.md). No feature work before this passes. |
| M1 | Connect + header + keyspace | CONN, HEAD, KEYS, CMD-1, help/hint bar skeleton, navigation stack, layouts. | AC-1..6b, AC-19 |
| M2 | Value views | VIEW for all types, formats, paging, size checks, CAP basics, CMD log. | AC-8..11, AC-17 |
| M3 | Editing, guards, read-only | EDIT, RAW, guarded commands, confirmation dialogs, READ, full CAP. | AC-7, 12..16, 18 |
| M4 | Polish and release | NO_COLOR and colourless fallback, reconnect, docs (including `kubectl port-forward` / `ssh -L` recipes), goreleaser, container image, minimal mode (MIN). | AC-20..23 |

## 10. Roadmap

| When | Item |
|------|------|
| v1.1 | Key tree grouped by delimiter (first after v1). |
| v2 | Redis Cluster and Sentinel (see [ADR-0002](adr/0002-standalone-only-v1.md)). |
| Future | Built-in SSH tunnel. For now, document `kubectl port-forward` and `ssh -L`. |
| Future | Slowlog, client list, MONITOR views. |
| Future | Stream editing. |
| Future | RedisJSON viewer. |
| Future | Pub/sub. |
| Future | Decompression of gzip/zstd/snappy values. |
| Future | Skins and themes. |
| Future | Config file and saved connection profiles. |
| Future | Remappable keys. |
| Future | Clipboard beyond OSC52. |

## 11. Assumptions

These are defaults. The user may override any of them.

- **A1** License: MIT.
- **A2** Releases use goreleaser: `tar.gz` plus checksums for linux/darwin on amd64/arm64.
- **A3** A minimal multi-arch container image (scratch or distroless) is also published, so tardis can be used with `kubectl debug --image`.
- **A4** Testing: layered regression tests (unit, model, golden screens, command trace, integration, budgets) run by `make check` and CI on every change; see [ADR-0004](adr/0004-regression-test-layers.md). A manual `kubectl exec` test with `TERM` unset before release.
- **A5** Supported servers: Valkey 7.2+/8 and Redis 6.0+ (6.0 is needed for ACL, TLS and `SCAN TYPE`).
- **A6** Local dev path is `/Users/victorarsjad/Projects/personal/tardis`; the Go module path is `github.com/VictorArsjad/tardis`.
- **A8** The container image is based on `gcr.io/distroless/static` (about 2 MB, includes CA certificates for TLS to managed services, no shell).
- **A9** Database switching is `:db <n>` only. Tab after `:db ` completes from `INFO keyspace`, showing databases that hold keys. There is no separate db picker screen in v1.
- **A7** The cluster check in CONN-8 uses `INFO cluster` (falls back to `MOVED` replies on managed services that hide it).

## 12. Open questions

None at the moment.
