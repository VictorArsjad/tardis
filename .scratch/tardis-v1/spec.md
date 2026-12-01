# Spec: tardis v1

Status: ready-for-agent

Source of truth for requirement IDs: `docs/PRD.md`. Vocabulary: `GLOSSARY.md`. Decisions: ADR-0001 (Bubble Tea v2), ADR-0002 (standalone only), ADR-0003 (SCAN only, guarded commands), ADR-0004 (regression test layers).

## Problem Statement

`redis-cli` assumes you already know the commands. A developer or SRE who knows Redis a little ends up copying commands from search results and guessing what they do, often against a production instance, often from inside a Kubernetes pod where no GUI can run. A wrong guess (`KEYS *`, `DEL` on a huge key, `HGETALL` on a 5M-field hash) can stall the instance. Newcomers have no way to learn which command does what while getting their work done.

## Solution

tardis is one small static Go binary with a k9s-style terminal UI. You drop it into a pod or server, point it at a standalone Redis or Valkey instance with redis-cli-style flags or a URL, and browse, inspect and fix data with shortcuts. Every action shows the exact Redis command it sent: in the command bar, the command log and the help screen. tardis uses real Redis terms (`TTL 7200 (2h)`), so users learn Redis while they work. It is safe by default: SCAN-only browsing, paged reads after a size check, `UNLINK` instead of `DEL`, a confirmation with the exact command before every write, guarded raw commands, and an optional read-only mode. It runs with `TERM` unset and stays under ~15 MB on disk and ~30 MB of memory.

## User Stories

### Connecting

1. As an SRE, I want to connect with `-h`, `-p`, `-a`, `--user`, `-n` and `--tls` like redis-cli, so that I don't learn new flags.
2. As an SRE, I want to pass a `redis://` or `rediss://` URL as an argument, so that I can paste the connection string my app uses.
3. As an SRE, I want `REDIS_URL` and `REDISCLI_AUTH` to be read, so that I can connect without putting a password on the command line.
4. As an SRE, I want flags to override the URL and the URL to override `REDIS_URL`, so that I can tweak one part of a connection string.
5. As an SRE, I want to give a custom CA with `--cacert` or skip verification with `--insecure`, so that I can reach managed services and test setups over TLS.
6. As an SRE, I want password-only auth and ACL user + password auth, so that both old and new setups work.
7. As an SRE, I want a warning when I pass `-a`, so that I know the password is visible in the process list.
8. As an SRE, I want a one-line error and a non-zero exit when the connection fails, so that I see why at once and scripts can detect it.
9. As an SRE, I want a clear full-screen message when I connect to a Cluster node, so that I'm not misled by a partial keyspace.
10. As a developer, I want `tardis --version` to print the logo and version, so that I can check which build is in the pod.
11. As an SRE, I want tardis to start with no config file and no saved profiles, so that nothing is left on disk in the pod.

### Header

12. As an SRE, I want a header with `host:port`, server and version, role, database, key count, used memory and connected clients, laid out as three labelled lines, so that I know which instance I'm touching.
13. As an SRE, I want the header to refresh about every 5 s, so that the numbers stay current without me asking.
14. As an SRE, I want a failed refresh to keep the last values marked stale, so that a hiccup doesn't blank the screen.
15. As an SRE, I want a padlock in the header in read-only mode, so that I always know writes are off.
16. As a user, I want flash messages in the right column of the header, so that I notice results without them covering data.

### Browsing the keyspace

17. As a developer, I want a keys list with KEY, TYPE and TTL columns, so that I see the shape of the data at a glance.
18. As an SRE, I want the keys list loaded with `SCAN`, never `KEYS`, so that browsing never blocks the instance.
19. As a developer, I want the first page to show fast and `m` to load more, so that a 1M-key database is usable.
20. As an SRE, I want TYPE and TTL fetched with a pipeline, so that a page costs one round trip, not hundreds.
21. As a developer, I want `/` to filter keys with `SCAN MATCH`, so that I can narrow to a prefix like `session:*`.
22. As a newcomer, I want a filter without glob characters wrapped as `*text*` and the wrapped pattern shown, so that I learn how MATCH works.
23. As a developer, I want an exact key name in the filter to be checked with `EXISTS` first and pinned at the top, so that I know at once whether it exists, even in a huge keyspace.
24. As a developer, I want a "does not exist (EXISTS → 0)" flash when it's missing, so that I'm not left waiting on SCAN pages.
25. As a developer, I want to filter by type with `type:hash`, so that I can find all keys of one data type.
26. As a developer, I want TTL shown as `-1 (none)` or `7200 (2h)`, so that I read the Redis value and still get a hint.
27. As a developer, I want `ctrl-r` to restart the scan and keep my filter, so that I can see new keys.
28. As an SRE, I want the list capped at 10,000 keys with a "narrow your filter" warning, so that tardis's memory stays flat.
29. As a developer, I want key names that aren't valid UTF-8 shown as `\xNN` and still selectable, so that binary keys can be inspected.
30. As a developer, I want keys of an unsupported type listed as "unsupported type" with a flash on Enter, so that I know they exist but tardis can't open them.
31. As a developer, I want `:db <n>` to switch databases with `SELECT`, with tab completion, so that I learn `SELECT` and the header updates.

### Viewing values

32. As an SRE, I want tardis to check a value's size before reading it, so that opening a huge key never stalls the instance.
33. As a developer, I want the value pane title to show data type, size, TTL and format, so that I know what I'm looking at.
34. As a developer, I want small strings read with `GET` and large ones previewed with `GETRANGE` and paged with `m`, so that a 100 MB string opens safely.
35. As a developer, I want hashes shown as FIELD and VALUE, read with `HSCAN` (or `HGETALL` when small), so that big hashes page.
36. As a developer, I want lists shown with index and item, read with ranged `LRANGE`, so that long lists page.
37. As a developer, I want sets read with `SSCAN` (or `SMEMBERS` when small), so that big sets page.
38. As a developer, I want sorted sets shown as MEMBER and SCORE, read in ranges, so that I see the ranking.
39. As a developer, I want streams shown view-only with `XLEN`, `XRANGE`/`XREVRANGE` and paging, so that I can inspect events without risk.
40. As a developer, I want JSON detected and pretty-printed, so that config blobs are readable.
41. As a developer, I want binary values shown as hex + ASCII, so that I can read serialised data.
42. As a developer, I want `f` to cycle text → JSON → hex, so that I can override detection.
43. As a developer, I want the format to never change stored bytes, so that viewing is always safe.
44. As a developer, I want a flash and a return to the keys list when an open key is deleted or expires, so that I'm not looking at stale data.

### Editing

45. As a developer, I want every write to show a confirmation with the exact command, defaulting to No, so that I never change data by accident and I see what will run.
46. As a developer, I want `d` on a key to send `UNLINK`, so that deleting a big key doesn't block the instance.
47. As a developer, I want `d` on an element to send `HDEL`, `SREM` or `ZREM`, so that I can remove one element.
48. As a developer, I want deleting a list item to remove exactly the selected index (LSET tombstone + LREM, shown together), so that a duplicate value elsewhere isn't removed instead.
49. As a developer, I want `e` to edit a string with `SET … KEEPTTL`, so that editing doesn't drop the TTL.
50. As a developer, I want `e` to edit a hash field, list item or sorted-set score with `HSET`, `LSET` or `ZADD XX`, so that I fix one element without remembering syntax.
51. As a developer, I want editing a set member to show the remove and add together in one dialog, so that I see both commands.
52. As a developer, I want multi-line values edited in a built-in text area with `ctrl-s` to save, so that I don't need `$EDITOR` in a pod.
53. As a developer, I want a warning (not a block) when an edited JSON value is invalid, so that I catch typos without being stopped.
54. As a developer, I want what I typed saved byte for byte, so that tardis never re-encodes my data.
55. As a developer, I want `a` to add a key (name, data type, value) with `SET … NX` or the type's add command, so that I can create test data.
56. As a developer, I want `a` in a value view to add an element with `HSET`, `RPUSH`, `SADD` or `ZADD`, so that I can extend a collection.
57. As an SRE, I want `t` to set a TTL with `EXPIRE` and an empty or `-1` input to send `PERSIST`, so that I manage expiry in Redis terms.
58. As an SRE, I want `p` as a direct `PERSIST`, so that removing a TTL is one key.
59. As a developer, I want `r` to rename with `RENAMENX` and only offer `RENAME` after a data-loss warning, so that I never overwrite a key silently.
60. As a developer, I want `y` to copy the key name over OSC52, so that copying works inside `kubectl exec`.
61. As a developer, I want the key and the header key count refreshed after a write, so that I see the result.

### Raw commands and guards

62. As a developer, I want `:` to open a raw command prompt with a scrollable reply pane, so that I can run anything the shortcuts don't cover.
63. As a developer, I want history with up/down and tab completion of command names, so that the prompt is quick to use.
64. As a newcomer, I want replies rendered like redis-cli, so that what I learn transfers.
65. As an SRE, I want large replies truncated with a note, so that one command can't flood memory.
66. As an SRE, I want `KEYS` refused with a hint to use `SCAN` or `/`, so that nobody blocks the instance by habit.
67. As an SRE, I want `DEL` rewritten to `UNLINK` and the rewrite shown, so that deletes stay non-blocking and nothing happens silently.
68. As an SRE, I want `FLUSHDB` and `FLUSHALL` to require typing the database name (or `all`), so that a flush is never a typo.
69. As an SRE, I want `HGETALL`, `SMEMBERS`, full `LRANGE`/`ZRANGE`/`XRANGE` and `GET` size-checked first, with an offer to open the paged view, so that a raw read can't stall the instance.
70. As an SRE, I want admin commands (`DEBUG`, `SHUTDOWN`, `CONFIG SET`, `MONITOR`, …) refused with "not available in tardis v1", so that tardis can't take an instance down.
71. As a developer, I want blocking commands (`BLPOP`, `XREAD BLOCK`, …) refused, so that the UI never freezes.
72. As an SRE, I want raw writes to go through the same confirmation as shortcuts, so that the safety rules have no back door.
73. As an SRE, I want unknown commands treated as writes, so that the guard fails safe.

### Command bar and log

74. As a newcomer, I want the command bar to always show the last command, ✓/✗, item count and latency, so that I learn what each action does.
75. As a developer, I want `L` to open a log of every command this session with time and result, so that I can audit or copy what tardis did.
76. As a developer, I want background commands marked `auto` and hideable with `a`, so that the log is readable.
77. As a developer, I want `y` in the log to copy a command, so that I can reuse it in a script.
78. As an SRE, I want passwords never shown in the log, so that I can share my screen safely.
79. As an SRE, I want the log capped in memory, so that a long session doesn't grow tardis's memory.

### Help and navigation

80. As a newcomer, I want `?` to list every shortcut for the current view with the Redis command behind it, so that I learn the commands.
81. As a user, I want the hint bar and help generated from the same definitions, so that they never disagree.
82. As a user, I want the hint bar to show only keys valid in the current view and mode, so that I'm not offered actions that won't work.
83. As a user, I want a breadcrumb like `db0 › user:1042 (hash)` in the pane title, so that I know where I am.
84. As a user on a wide terminal (≥ 100 columns), I want the keys list and value side by side, so that I can browse and read at once.
85. As a user on a narrow terminal, I want one pane at a time with Enter and Esc, so that tardis works at 80x24.
86. As a user, I want `j`/`k`, arrows, `g`/`G` and Esc to work the same in every list, and to quit only with `:q` or ctrl-c (never a bare `q`), so that I learn the keys once and can't quit by accident.
87. As a user, I want keyboard input never blocked by a slow command, with a timeout flash, so that the UI stays responsive.

### Read-only mode

88. As an SRE on production, I want `--readonly` to hide write shortcuts and refuse raw writes, so that I can't change data by accident.
89. As an SRE, I want no runtime toggle out of read-only mode, so that I can't leave it by mistake.
90. As an SRE connected to a replica, I want `READONLY` errors shown as a flash, so that I understand why a write failed.

### Managed services

91. As an SRE on ElastiCache, Azure or Memorystore, I want features that need a blocked command hidden with a one-time flash, so that tardis keeps working.
92. As an SRE, I want tardis never to crash on a disabled command, so that I can rely on it on any provider.
93. As a user, I want the help screen to mark hidden features "unavailable here" with the reason, so that I know why a key is missing.
94. As an SRE, I want an error screen with the reason if `SCAN` itself is refused, so that I know tardis can't browse this instance.

### Running in a pod

95. As an SRE, I want one static binary for linux/darwin on amd64/arm64, so that I can copy it into any container.
96. As an SRE, I want tardis to run with `TERM` unset or `dumb` and no terminfo, so that it works in `kubectl exec`.
97. As an SRE, I want ASCII fallbacks (plain logo, ASCII borders, reverse-video selection) on limited terminals, so that the screen is never garbage.
98. As an SRE, I want `NO_COLOR` respected, so that tardis fits my terminal setup.
99. As an SRE, I want flat memory regardless of keyspace or value size, so that tardis never gets OOM-killed in a small pod.
100. As an SRE, I want no telemetry and no traffic except to my instance, so that tardis is safe in locked-down networks.
101. As an SRE, I want tardis to reconnect with backoff after a connection loss while the UI stays usable, so that a failover doesn't kill my session.
102. As an SRE, I want a distroless container image, so that I can use `kubectl debug --image`.

### Contributors (people and AI agents)

103. As a contributor, I want `make check` to run the same gate as CI, so that I know a change passes before I push.
104. As a maintainer, I want CI to fail if any forbidden command (`KEYS`, `DEL`, unchecked `HGETALL`, …) is ever sent in a test, so that the safety promise can't regress.
105. As a maintainer, I want golden screen tests, so that layout changes show up as diffs in review.
106. As a maintainer, I want integration tests against Redis 6.0, 7.x and Valkey 7.2 and 8, so that compatibility doesn't regress.
107. As a maintainer, I want CI to fail when the binary grows past ~15 MB or startup breaks with `TERM` unset, so that the pod footprint doesn't regress.

### Small terminals

108. As an SRE in a short `kubectl exec` window or a split `tmux` pane, I want minimal mode, which shows only `host:port`, the database and the data, so that the few rows I have go to the keys and values.
109. As an SRE, I want `replica`, `RO`, `stale` and write or error results to appear in minimal mode only when they apply, so that I still notice anything unusual.
110. As a user, I want `z` to toggle minimal mode without losing my selection, filter or scan position, and `--minimal` to start in it, with it on automatically below 24 rows.

## Implementation Decisions

### Test seams (fewest and highest)

- **Primary seam: the root app model plus a command executor.** Tests build the root Bubble Tea model with an executor, feed it a window size and key presses, run the returned commands to completion, and assert on two outputs: the rendered screen text and the recorded command trace. Every feature story above is testable through this one seam. With a fake executor this is a fast unit test; with the real go-redis executor against a live server it's an integration test. Same test helpers either way.
- **Secondary seam: connection config resolution.** A pure function from command-line args plus an environment map to a resolved connection config (or an error). It runs before the UI exists, so it can't go through the primary seam. Covers CONN-2..5, CONN-11.
- **Budget seam: the built binary.** CI scripts check size and startup with `TERM` unset/dumb. No code seam needed.
- No other seams. Guard rules, format detection, TTL text and command building are tested through the primary seam unless a table-driven test at the module's own interface is clearly cheaper (pure functions only, e.g. guard classification and TTL text).

### Modules

- **Config**: resolves flags, positional URL, `REDIS_URL`, `REDISCLI_AUTH` and defaults by the CONN-4 precedence. Produces host, port, user, password, database, TLS settings, read-only flag. Never logs the password.
- **Executor** (the deep module behind the primary seam): the only path to Redis. Interface roughly: run one command, run a pipeline, both with a context and the default 5 s timeout. Every call produces a command record: time, args (password redacted, long args shortened for display), ok/error, item count, latency, and an `auto` flag for background calls. The real implementation wraps go-redis v9 and records through a go-redis hook. The fake replays scripted replies and records the same way.
- **Connection**: dials, authenticates, selects the database, reads `INFO` once. Detects Cluster (`cluster_enabled:1` or `MOVED`) and reports it. Probes capabilities lazily: the first `unknown command` / `NOPERM` / disabled reply for a feature marks it unavailable for the session (CAP).
- **Guard**: classifies a raw command line into one of: allow, refuse (with reason), rewrite (e.g. `DEL` → `UNLINK`), confirm-write, type-back (flush), size-check-first. Write detection uses `COMMAND INFO` flags when available, a built-in write list otherwise; unknown commands are writes. Read-only mode turns confirm-write into refuse. Pure, no I/O except a `COMMAND INFO` lookup supplied by the caller.
- **Keyspace**: SCAN paging with MATCH/TYPE, glob wrapping, the `EXISTS` exact lookup pinned at the top, pipelined `TYPE`+`TTL` per page, the 10,000-key cap, escaping of non-UTF-8 names.
- **Value readers**: one per data type. Size check first, then a small read or a paged read past the threshold (~1,000 elements, ~64 KB). Streams are read-only. Unsupported types never open.
- **Format**: detects text/JSON/hex, renders each, cycles with `f`. View-only: never used on the write path.
- **Writes**: builds the exact command(s) for every EDIT action, including the list tombstone pair and the set remove+add pair. The confirmation dialog shows exactly what this module returns, and the executor sends exactly that.
- **Keymap**: the single table of shortcuts per view: key, label, Redis command(s), write flag, required capability. The hint bar, help screen and read-only hiding all read from it (HELP-2).
- **Views**: header, keys list, value view per type, text-area editor, confirmation dialog, type-back dialog, raw prompt and reply pane, command log, help, full-screen messages (Cluster, SCAN refused).
- **Layout mode** (minimal or full, MIN): one decision in the root app, made from `--minimal`, the terminal height and `z`, and handed to the views as a single value. Views read it and render accordingly (which header lines, border, hint bar, command bar and TTL form). Views never check the terminal height or the flag themselves, so there are no scattered `if minimal` branches. Switching mode only changes how the same state is drawn.
- **Root app**: navigation stack (breadcrumb), focus, layout switch at 100 columns, flash queue, header refresh tick (paused during dialogs), reconnect with backoff.

### Behavioural decisions

- Frame is k9s style: header above the border, the border frames only the data, pane titles in the top border, hint bar and command bar below. Selection is a full-width highlight.
- ANSI Shadow block logo on `--version` and the connecting screen; plain `tardis v1.0.0` on ASCII-only terminals.
- No colour configuration: one built-in theme, `NO_COLOR` respected.
- Every Redis call is a Bubble Tea command; `Update` never blocks.
- The executor is created once per session and shared; the command log and command bar read its records.

## Testing Decisions

- Good tests check external behaviour only: what the user sees on screen and which Redis commands were sent, in order. They don't reach into model fields or private functions. A refactor that keeps behaviour must not break a test.
- Test names carry the requirement or AC ID (`TestAC13_KeysRefused`, `TestKEYS11_ExactLookup`).
- Layers (ADR-0004): unit (pure functions), model (primary seam with fake executor), golden screens (`View()` at 80x24 and 120x40 with `NO_COLOR`, `-update` flag to regenerate), command trace (go-redis hook), integration (`integration` build tag, Docker Compose with plain, TLS and cluster-mode servers, matrix Redis 6.0 / 7.4 / Valkey 7.2 / 8), budgets (binary size, `TERM` unset/dumb startup), static (`vet`, `staticcheck`, `-race`, `govulncheck`).
- A suite-wide trace check fails any test in which a forbidden command (NFR-10) is sent.
- In CI a missing test server fails the test; locally it skips.
- Latency targets (NFR-13, NFR-14) are benchmarks that report, not pass/fail gates. Memory growth (AC-10) is a pass/fail gate.
- No miniredis (gives false passes on commands tardis relies on).
- Prior art: none in this repo yet. The learning demo (`tardis-bubbletea-demo`) rendered `View()` at fixed sizes in a throwaway test; golden tests formalise that.
- The CI workflow, `make check`, the trace hook and one golden screen are built in M0, before feature work.

## Out of Scope

Redis Cluster and Sentinel (v2, ADR-0002); key tree (v1.1); built-in SSH tunnel; slowlog, client list and MONITOR views; stream editing; RedisJSON viewer; pub/sub; decompression; skins and colour configuration; config file and saved profiles; remappable keys; clipboard beyond OSC52; `$EDITOR` integration; runtime toggle of read-only mode; blocking commands.

## Further Notes

- Milestones (PRD §9): M0 spike and regression gate → M1 connect, header, keyspace → M2 value views → M3 editing, guards, read-only → M4 polish and release. M0 blocks everything.
- Assumption recorded: the two test seams above were chosen without a separate review; change them here before `/to-tickets` if they don't fit.
- Mockups (d)–(g) in the PRD (popups) still use the old frame style; they are illustrative only.
