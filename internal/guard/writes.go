package guard

import "strings"

// The built-in command tables RAW-8 falls back on when COMMAND INFO gives no
// answer (a server or proxy that hides it, or a call that failed). They are
// hand-written from the Redis 7.4 command reference (https://redis.io/docs/latest/commands/,
// each command's `write` flag in its commands/*.json) plus the Valkey 8 additions, and
// kept in this one file. Commands a newer server adds are caught by "unknown
// commands are writes" until they are listed. The integration test
// TestRAW8_BuiltInListMatchesTheServer compares them with a real server's flags.

// writes are the commands with the `write` flag, whatever their arguments.
var writes = set(
	// strings and keys
	"APPEND", "BITFIELD", "BITOP", "COPY", "DECR", "DECRBY", "DEL", "EXPIRE", "EXPIREAT", "FLUSHALL", "FLUSHDB",
	"GETDEL", "GETEX", "GETSET", "INCR", "INCRBY", "INCRBYFLOAT", "MIGRATE", "MOVE", "MSET", "MSETNX", "PERSIST",
	"PEXPIRE", "PEXPIREAT", "PSETEX", "RENAME", "RENAMENX", "RESTORE", "RESTORE-ASKING", "SET", "SETBIT", "SETEX",
	"SETNX", "SETRANGE", "SORT", "SWAPDB", "UNLINK",
	// hashes
	"HDEL", "HGETDEL", "HGETEX", "HINCRBY", "HINCRBYFLOAT", "HMSET", "HSET", "HSETEX", "HSETNX", "HEXPIRE",
	"HEXPIREAT", "HPEXPIRE", "HPEXPIREAT", "HPERSIST",
	// lists
	"BLMOVE", "BLMPOP", "BLPOP", "BRPOP", "BRPOPLPUSH", "LINSERT", "LMOVE", "LMPOP", "LPOP", "LPUSH", "LPUSHX",
	"LREM", "LSET", "LTRIM", "RPOP", "RPOPLPUSH", "RPUSH", "RPUSHX",
	// sets
	"SADD", "SDIFFSTORE", "SINTERSTORE", "SMOVE", "SPOP", "SREM", "SUNIONSTORE",
	// sorted sets
	"BZMPOP", "BZPOPMAX", "BZPOPMIN", "ZADD", "ZDIFFSTORE", "ZINCRBY", "ZINTERSTORE", "ZMPOP", "ZPOPMAX", "ZPOPMIN",
	"ZRANGESTORE", "ZREM", "ZREMRANGEBYLEX", "ZREMRANGEBYRANK", "ZREMRANGEBYSCORE", "ZUNIONSTORE",
	// geo, hyperloglog, streams
	"GEOADD", "GEORADIUS", "GEORADIUSBYMEMBER", "GEOSEARCHSTORE", "PFADD", "PFMERGE",
	"XACK", "XACKDEL", "XADD", "XAUTOCLAIM", "XCLAIM", "XDEL", "XDELEX", "XREADGROUP", "XSETID", "XTRIM",
)

// sideEffects are commands the server does not flag `write` but that act on
// others (every subscriber gets the message): they are confirmed like writes.
var sideEffects = set("PUBLISH", "SPUBLISH")

// reads are the commands without the `write` flag that take no subcommand.
// PFCOUNT is in it as the servers flag it: `readonly` (it may rewrite the
// HyperLogLog's cached cardinality, which is not a change of the data).
var reads = set(
	"BITCOUNT", "BITFIELD_RO", "BITPOS", "DBSIZE", "DUMP", "ECHO", "EXISTS", "EXPIRETIME", "GEODIST", "GEOHASH",
	"GEOPOS", "GEORADIUS_RO", "GEORADIUSBYMEMBER_RO", "GEOSEARCH", "GET", "GETBIT", "GETRANGE", "HEXISTS",
	"HEXPIRETIME", "HGET", "HGETALL", "HKEYS", "HLEN", "HMGET", "HPEXPIRETIME", "HPTTL", "HRANDFIELD", "HSCAN",
	"HSTRLEN", "HTTL", "HVALS", "INFO", "LASTSAVE", "LCS", "LINDEX", "LLEN", "LOLWUT", "LPOS", "LRANGE", "MGET",
	"PEXPIRETIME", "PFCOUNT", "PING", "PTTL", "RANDOMKEY", "ROLE", "SCAN", "SCARD", "SDIFF", "SINTER", "SINTERCARD",
	"SISMEMBER", "SMEMBERS", "SMISMEMBER", "SORT_RO", "SRANDMEMBER", "SSCAN", "STRLEN", "SUBSTR", "SUNION", "TIME",
	"TOUCH", "TTL", "TYPE", "XLEN", "XPENDING", "XRANGE", "XREAD", "XREVRANGE", "ZCARD", "ZCOUNT", "ZDIFF",
	"ZINTER", "ZINTERCARD", "ZLEXCOUNT", "ZMSCORE", "ZRANDMEMBER", "ZRANGE", "ZRANGEBYLEX", "ZRANGEBYSCORE", "ZRANK",
	"ZREVRANGE", "ZREVRANGEBYLEX", "ZREVRANGEBYSCORE", "ZREVRANK", "ZSCAN", "ZSCORE", "ZUNION",
)

// containerReads are the commands with subcommands, and the subcommands that
// do not write. A subcommand not listed is a write (or a new one): the tables
// of tables.go's subs are merged in by init.
var containerReads = map[string]map[string]bool{
	"OBJECT": set("ENCODING", "FREQ", "IDLETIME", "REFCOUNT", "HELP"),
	"MEMORY": set("USAGE", "STATS", "DOCTOR", "MALLOC-STATS", "HELP"),
	"XINFO":  set("STREAM", "GROUPS", "CONSUMERS", "HELP"),
	// XGROUP: only HELP is a read. CREATE, CREATECONSUMER, DELCONSUMER, DESTROY
	// and SETID write (Redis 6.0 flags the whole command `write`).
	"XGROUP":  set("HELP"),
	"PUBSUB":  set("CHANNELS", "NUMSUB", "NUMPAT", "SHARDCHANNELS", "SHARDNUMSUB", "HELP"),
	"COMMAND": set("COUNT", "DOCS", "GETKEYS", "GETKEYSANDFLAGS", "INFO", "LIST", "HELP"),
}

func init() {
	for name, ok := range subs {
		containerReads[name] = ok
	}
}

// builtinWrite is RAW-8's fallback: write when the command is on the write
// list, when it is not on the read list, or when it is a container's
// subcommand that is not known to be a read. A container with no subcommand is
// a write too: Redis 6.0 flags XGROUP as one command, and the fallback cannot
// tell which subcommand will be meant.
func builtinWrite(name string, args []string) bool {
	if writes[name] || sideEffects[name] {
		return true
	}
	if ok, found := containerReads[name]; found {
		return len(args) < 2 || !ok[strings.ToUpper(args[1])]
	}
	return !reads[name]
}

// IsWrite reports whether args (name first) is a write command by the
// built-in tables above: the classifier the command-trace tests check the
// recorded commands against (AC-15).
func IsWrite(args []string) bool {
	if len(args) == 0 {
		return false
	}
	return builtinWrite(strings.ToUpper(args[0]), args)
}

// alwaysWrite are the commands confirmed whatever the server's flags say.
