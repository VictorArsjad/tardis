package guard

import (
	"sort"
	"strings"

	"github.com/VictorArsjad/tardis/internal/msg"
)

// What is refused outright, and why. The rule for leaving a command out of v1
// (RAW-5 names DEBUG, SHUTDOWN, CONFIG SET, MONITOR, ...): it can stop or
// reconfigure the server, run code on it, block the connection, or change the
// state of a connection that tardis shares between its calls (the executor
// pools connections; a SELECT or a WATCH would stay on one of them).

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// admin commands stop, reconfigure, persist or replicate the server (RAW-5), or
// are the replication protocol itself. DEBUG, SHUTDOWN, MONITOR, SAVE, REPLICAOF
// and SLAVEOF are RAW-5's own list; BGSAVE, BGREWRITEAOF and FAILOVER, MODULE
// and the replication handshake are the same kind of command and were added.
var admin = set("DEBUG", "SHUTDOWN", "MONITOR", "SAVE", "BGSAVE", "BGREWRITEAOF", "REPLICAOF", "SLAVEOF",
	"FAILOVER", "MODULE", "SYNC", "PSYNC", "REPLCONF", "PFDEBUG", "PFSELFTEST")

// scripts run arbitrary code on the server, read-only or not.
var scripts = set("EVAL", "EVALSHA", "EVAL_RO", "EVALSHA_RO", "SCRIPT", "FUNCTION", "FCALL", "FCALL_RO")

// blocking commands hold the connection until the server answers, which can be
// never (RAW-9); transactions and subscriptions are in this table too, as they
// hold a connection's state.
var blocking = set("BLPOP", "BRPOP", "BLMOVE", "BRPOPLPUSH", "BZPOPMIN", "BZPOPMAX", "BLMPOP", "BZMPOP",
	"WAIT", "WAITAOF", "SUBSCRIBE", "PSUBSCRIBE", "SSUBSCRIBE", "UNSUBSCRIBE", "PUNSUBSCRIBE", "SUNSUBSCRIBE",
	"MULTI", "EXEC", "WATCH", "UNWATCH", "DISCARD")

// connState commands change what the connection is (database, protocol, user,
// name, reply mode): tardis's calls share pooled connections, so the change
// would land on whichever one served it. `:db` is the way to change database.
var connState = set("SELECT", "HELLO", "AUTH", "RESET", "QUIT", "READONLY", "READWRITE", "ASKING")

// subs are the commands whose subcommands decide what they do: only the
// listed (read-only) subcommands run, the rest is refused as admin, or as
// connection state for the ones named in subState.
var subs = map[string]map[string]bool{
	"CONFIG":  set("GET"),
	"CLIENT":  set("GETNAME", "ID", "INFO", "LIST", "TRACKINGINFO", "GETREDIR", "HELP"),
	"CLUSTER": set("INFO", "NODES", "SLOTS", "SHARDS", "KEYSLOT", "COUNTKEYSINSLOT", "GETKEYSINSLOT", "MYID", "MYSHARDID", "LINKS", "COUNT-FAILURE-REPORTS", "REPLICAS", "SLAVES", "HELP"),
	"ACL":     set("LIST", "USERS", "GETUSER", "WHOAMI", "CAT", "GENPASS", "DRYRUN", "HELP"),
	"SLOWLOG": set("GET", "LEN", "HELP"),
	"LATENCY": set("LATEST", "HISTORY", "GRAPH", "DOCTOR", "HISTOGRAM", "HELP"),
	// OBJECT HELP and MEMORY DOCTOR/PURGE are left out: tardis asks for what a key
	// is, not for the server's own advice. COMMAND is limited to named commands.
	"OBJECT":  set("ENCODING", "FREQ", "IDLETIME", "REFCOUNT"),
	"MEMORY":  set("USAGE", "STATS", "MALLOC-STATS"),
	"COMMAND": set("COUNT", "INFO", "DOCS", "GETKEYS", "GETKEYSANDFLAGS"),
}

// form is the number of words (the name included) a subcommand takes: exactly
// n, or at least n when open (the words are names the user lists).
type form struct {
	n    int
	open bool
}

func (f form) fits(words int) bool { return words == f.n || f.open && words > f.n }

// arity are the exact forms of the subcommands whose reply is bounded only
// when they have the shape the server documents: an extra word is refused
// here, not left for the server to read as an option.
var arity = map[string]map[string]form{
	"OBJECT":  {"ENCODING": {3, false}, "FREQ": {3, false}, "IDLETIME": {3, false}, "REFCOUNT": {3, false}},
	"MEMORY":  {"STATS": {2, false}, "MALLOC-STATS": {2, false}},
	"COMMAND": {"COUNT": {2, false}, "INFO": {3, true}, "DOCS": {3, true}, "GETKEYS": {3, true}, "GETKEYSANDFLAGS": {3, true}},
	"CLIENT":  {"GETNAME": {2, false}, "ID": {2, false}, "INFO": {2, false}, "TRACKINGINFO": {2, false}, "GETREDIR": {2, false}},
}

// heavy commands do work or use memory that grows with the values, whatever
// their reply: LCS and STRALGO are O(N*M) in time and memory, SORT sorts the
// whole key, and LOLWUT draws as big a picture as its arguments say.
var heavy = set("LCS", "STRALGO", "SORT", "SORT_RO", "LOLWUT")

// subState are the subcommands of subs' commands that change the connection
// instead of the server.
var subState = map[string]map[string]bool{
	"CLIENT": set("SETNAME", "SETINFO", "REPLY", "TRACKING", "CACHING", "NO-EVICT", "NO-TOUCH"),
}

// refused is the verdict for a command that is left out of v1, blocks, or
// changes the connection.
func (g Guard) refused(name string, args []string) (Verdict, bool) {
	switch {
	case name == "KEYS":
		pat := "<pattern>"
		if len(args) > 1 {
			pat = args[1]
		}
		v := refuse(msg.RawKeysRefused)
		v.Hint = msg.RawKeysHint(pat)
		return v, true
	case admin[name]:
		return refuse(msg.RawAdmin), true
	case scripts[name]:
		return refuse(msg.RawScript), true
	case heavy[name]:
		return refuse(msg.RawHeavy), true
	case blocking[name]:
		return refuse(msg.RawBlocking), true
	case connState[name]:
		return refuse(msg.RawConnState), true
	case name == "XREAD" || name == "XREADGROUP":
		_, block, _, ok := streamOpts(args, name == "XREADGROUP")
		switch {
		case !ok:
			return refuse(msg.RawStreamArgs), true
		case block:
			return refuse(msg.RawBlocking), true
		}
		return Verdict{}, false
	}
	if ok, found := subs[name]; found {
		sub := ""
		if len(args) > 1 {
			sub = strings.ToUpper(args[1])
		}
		switch {
		case ok[sub]:
			if f, has := arity[name][sub]; has && !f.fits(len(args)) {
				return refuse(msg.RawArity), true
			}
			return Verdict{}, false
		case subState[name][sub]:
			return refuse(msg.RawConnState), true
		case name == "COMMAND":
			return refuse(msg.RawCommandDump), true
		}
		return refuse(msg.RawAdmin), true
	}
	return Verdict{}, false
}

// RefusedNames are the lower-case names of the commands refused whatever their
// arguments (KEYS and the admin, script, heavy, blocking and connection-state
// tables), for a test that checks each exists on the servers tardis supports.
func RefusedNames() []string {
	var out []string
	for _, t := range []map[string]bool{admin, scripts, heavy, blocking, connState, set("KEYS")} {
		for n := range t {
			out = append(out, strings.ToLower(n))
		}
	}
	sort.Strings(out)
	return out
}
