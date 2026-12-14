# tardis

tardis (Terminal Access for Remote DIctionary Server) is a terminal UI for browsing and editing a Redis instance without memorising redis-cli. It uses real Redis vocabulary throughout so users learn Redis while they work.

## Redis concepts

**Instance**:
One Redis server process that tardis is connected to.
_Avoid_: Cluster (unless it really is a Redis Cluster), server, node

**Database**:
One of the numbered logical keyspaces inside an instance (db0, db1, …), switched with SELECT.
_Avoid_: DB index, namespace

**Keyspace**:
The full set of keys in the current database.

**Key**:
A named entry in the keyspace. It has exactly one data type, a value, and optionally a TTL.
_Avoid_: Record, entry, item

**Value**:
The data stored under a key. Its shape depends on the key's data type.

**Data type**:
The Redis type of a key: string, hash, list, set, sorted set, stream, or a module type.
_Avoid_: Kind, format

**Element**:
One member of a collection value: a hash field, a list item, a set member, a sorted-set member with its score, or a stream entry.
_Avoid_: Row, child

**Tombstone**:
The unique placeholder (`__tardis_del_` and 16 random bytes in hex) a list delete writes at the selected index with LSET, so that `LREM key 1 <tombstone>` removes that one item and not an equal value earlier in the list.

**TTL**:
The time left before Redis deletes a key, in seconds. -1 means it never expires. tardis shows it in Redis terms, with a human-readable hint next to it (e.g. `7200 (2h)`).
_Avoid_: Expiry, "expires in"

**Format**:
How tardis shows a value's bytes: text, JSON, or hex. A format is a way of viewing; it never changes the stored bytes.
_Avoid_: Encoding (that is Redis's internal OBJECT ENCODING)

## tardis concepts

**Command bar**:
The always-visible bottom line showing the last Redis command tardis sent, whether it worked, and how long it took.

**Command log**:
The scrollable history of every Redis command tardis sent in this session.

**Raw command**:
A Redis command the user types directly at the `:` prompt, outside the shortcuts.
_Avoid_: Query, CLI mode

**Guarded command**:
A command tardis blocks, rewrites, or confirms because it is destructive or can slow the instance (e.g. KEYS, FLUSHALL, DEL on a large key).

**Read-only mode**:
A session mode in which tardis refuses every command that changes data.

**Minimal mode**:
A display mode (also called zen mode) that shows only where the user is, the data, and anything unusual or wrong. Toggled with `z`. It changes how the screen is drawn, never what tardis sends to Redis.
_Avoid_: Compact mode, quiet mode

**Unsupported type**:
A data type tardis lists in the keyspace but cannot open in its value view.

**Capability**:
A feature tardis needs from the instance (a header field, the key count, a shortcut), named by the command that serves it. It is available until the first reply to that command is an unknown-command, NOPERM or disabled-command error (a **refused command**); then it is unavailable for the rest of the session, never flipped back. A guard refusal and a network fault are not a refused command.
_Avoid_: Permission, feature flag
