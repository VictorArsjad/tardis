package guard_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/guard"
)

func args(line string) []string { return strings.Fields(line) }

// classify mirrors what the app does: when the classifier asks for COMMAND
// INFO, the lookup fails (the server did not answer), and it is asked again.
func classify(g guard.Guard, line string) guard.Verdict {
	v := g.Classify(args(line))
	if v.Kind == guard.NeedInfo {
		g.Info = map[string]guard.Info{strings.ToLower(v.Lookup): {State: guard.InfoUnavailable}}
		v = g.Classify(args(line))
	}
	return v
}

func send(v guard.Verdict) string { return strings.Join(v.Args, " ") }

func TestRAW5_ReadCommandsAreAllowedAsTyped(t *testing.T) {
	for _, line := range []string{
		"PING", "ping", "ECHO hi", "TYPE k", "TTL k", "PTTL k", "EXISTS a b", "STRLEN k", "HLEN k",
		"LLEN k", "SCARD k", "ZCARD k", "XLEN k", "DBSIZE", "INFO", "INFO memory", "TIME",
		"OBJECT ENCODING k", "object freq k", "OBJECT IDLETIME k", "OBJECT REFCOUNT k", "MEMORY USAGE k", "MEMORY USAGE k SAMPLES 5",
		"GETRANGE k 0 100", "HEXISTS h f", "SISMEMBER s m", "ZSCORE z m", "ZRANK z m", "SCAN 0", "SCAN 0 MATCH a* COUNT 100", "HSCAN h 0", "SSCAN s 0", "ZSCAN z 0", "SCAN 0 COUNT 1", "scan 0 count 1000",
		"HSCAN h 0 MATCH a* COUNT 10 NOVALUES", "SCAN 0 MATCH COUNT COUNT 5",
		"COMMAND DOCS get hget", "COMMAND INFO get", "COMMAND COUNT",
		"CLIENT GETNAME", "client id", "CLIENT LIST", "CONFIG GET maxmemory", "config get *",
		"XINFO STREAM s", "XREAD COUNT 10 STREAMS s 0", "LRANGE l 0 99", "LRANGE l -100 -1",
		"ZRANGE z 0 999", "ZRANGE z 0 10 WITHSCORES", "XRANGE s - + COUNT 100", "HGETALL_NOT_A_COMMAND_BUT_READ_BY_TABLE",
		"CLUSTER INFO", "ACL WHOAMI", "SLOWLOG GET", "PUBSUB CHANNELS",
	} {
		v := classify(guard.Guard{}, line)
		if line == "HGETALL_NOT_A_COMMAND_BUT_READ_BY_TABLE" {
			if v.Kind != guard.ConfirmWrite { // unknown commands are writes (RAW-8)
				t.Errorf("%q: %+v, want ConfirmWrite", line, v)
			}
			continue
		}
		if v.Kind != guard.Allow || !strings.EqualFold(send(v), line) || v.Changed {
			t.Errorf("%q: %+v, want Allow as typed", line, v)
		}
	}
}

func TestRAW5_KeysIsRefusedWithAHintThatNamesThePattern(t *testing.T) {
	for line, pat := range map[string]string{"KEYS *": "*", "keys user:*": "user:*", "KEYS": "<pattern>"} {
		v := classify(guard.Guard{}, line)
		if v.Kind != guard.Refuse || !strings.Contains(v.Reason, "KEYS") {
			t.Errorf("%q: %+v", line, v)
		}
		if want := "Try: SCAN 0 MATCH " + pat + " COUNT 200, or press / in the keys list"; v.Hint != want {
			t.Errorf("%q hint = %q, want %q", line, v.Hint, want)
		}
	}
}

func TestAC14_AdminCommandsAreRefused(t *testing.T) {
	for _, line := range []string{
		"DEBUG SLEEP 5", "debug object k", "SHUTDOWN", "SHUTDOWN NOSAVE", "CONFIG SET maxmemory 1", "CONFIG REWRITE", "CONFIG RESETSTAT",
		"MONITOR", "SAVE", "BGSAVE", "BGREWRITEAOF", "REPLICAOF host 6379", "SLAVEOF NO ONE", "FAILOVER", "SYNC", "PSYNC x 1",
		"CLUSTER ADDSLOTS 1", "CLUSTER RESET", "CLUSTER FAILOVER", "CLUSTER SETSLOT 1 STABLE", "CLUSTER FORGET x",
		"ACL SETUSER u on", "ACL DELUSER u", "ACL LOAD", "ACL SAVE", "CLIENT KILL ID 1", "CLIENT PAUSE 1000", "CLIENT UNPAUSE",
		"MODULE LOAD x.so", "EVAL x 0", "EVALSHA x 0", "EVAL_RO x 0", "SCRIPT FLUSH", "FUNCTION LOAD x", "FCALL f 0", "FCALL_RO f 0",
		"SLOWLOG RESET", "CONFIG", "CLIENT", "CLUSTER", "CLUSTER NOSUCH", "CLIENT NOSUCH", "DEBUG",
	} {
		v := classify(guard.Guard{}, line)
		if v.Kind != guard.Refuse || !strings.Contains(v.Reason, "not available in tardis v1") {
			t.Errorf("%q: %+v, want Refuse: not available in tardis v1", line, v)
		}
	}
	if v := (guard.Guard{}).Classify(nil); v.Kind != guard.Refuse {
		t.Errorf("no words: %+v", v)
	}
}

func TestRAW9_BlockingAndConnectionStateCommandsAreRefused(t *testing.T) {
	for _, line := range []string{
		"BLPOP l 0", "BRPOP l 1", "BLMOVE a b LEFT RIGHT 0", "BRPOPLPUSH a b 0", "BZPOPMIN z 0", "BZPOPMAX z 0", "BLMPOP 0 1 l LEFT", "BZMPOP 0 1 z MIN",
		"XREAD BLOCK 0 STREAMS s $", "xread count 1 block 5 streams s 0", "XREADGROUP GROUP g c BLOCK 0 STREAMS s >", "WAIT 1 0", "WAITAOF 1 0 0",
		"SUBSCRIBE c", "PSUBSCRIBE c*", "SSUBSCRIBE c", "MULTI", "EXEC", "WATCH k", "UNWATCH", "DISCARD",
		"SELECT 3", "HELLO 3", "AUTH pw", "CLIENT SETNAME x", "CLIENT REPLY OFF", "CLIENT TRACKING ON", "RESET", "QUIT", "READONLY",
	} {
		v := classify(guard.Guard{}, line)
		if v.Kind != guard.Refuse || !strings.Contains(v.Reason, "not available in tardis v1") {
			t.Errorf("%q: %+v, want Refuse", line, v)
		}
	}
	if v := classify(guard.Guard{}, "XREAD STREAMS block 0"); v.Kind != guard.Allow { // block is a key name here
		t.Errorf("a stream named block: %+v", v)
	}
}

func TestRAW9_ReasonsNameTheirClass(t *testing.T) {
	for line, want := range map[string]string{
		"BLPOP l 0":  "blocking",
		"SELECT 1":   "connection",
		"EVAL x 0":   "script",
		"DEBUG HELP": "not available in tardis v1",
	} {
		if r := classify(guard.Guard{}, line).Reason; !strings.Contains(r, want) {
			t.Errorf("%q: reason %q lacks %q", line, r, want)
		}
	}
}

func TestAC13_DelIsRewrittenToUnlinkAndConfirmed(t *testing.T) {
	for line, want := range map[string]string{"DEL a b": "UNLINK a b", "del k": "UNLINK k"} {
		v := classify(guard.Guard{}, line)
		if v.Kind != guard.ConfirmWrite || send(v) != want || !v.Changed {
			t.Errorf("%q: %+v, want ConfirmWrite %q", line, v, want)
		}
	}
	if v := classify(guard.Guard{}, "UNLINK a"); v.Kind != guard.ConfirmWrite || v.Changed {
		t.Errorf("UNLINK: %+v", v)
	}
}

func TestAC13_FlushNeedsTheDatabaseNameOrAllTypedBack(t *testing.T) {
	cases := []struct {
		line, text string
		db         int
	}{
		{"FLUSHDB", "db0", 0}, {"flushdb async", "db7", 7}, {"FLUSHDB SYNC", "db15", 15}, {"FLUSHALL", "all", 3}, {"FLUSHALL ASYNC", "all", 0},
	}
	for _, c := range cases {
		v := classify(guard.Guard{DB: c.db}, c.line)
		if v.Kind != guard.TypeBack || v.TypeBack != c.text || !strings.EqualFold(send(v), c.line) {
			t.Errorf("%q: %+v, want TypeBack %q", c.line, v, c.text)
		}
	}
}

func TestRAW8_WriteDetectionFollowsTheServerFlagsThenTheBuiltInList(t *testing.T) {
	g := guard.Guard{Info: map[string]guard.Info{
		"set":     {State: guard.InfoOK, Write: true},
		"get":     {State: guard.InfoOK},
		"hello2":  {State: guard.InfoUnknown},
		"newcmd":  {State: guard.InfoOK, Write: true}, // a command the built-in list never heard of
		"oldread": {State: guard.InfoOK},
		"config":  {State: guard.InfoOK, Subs: map[string]bool{"get": false, "set": true}},
		"xgroup":  {State: guard.InfoOK, Subs: map[string]bool{"create": true, "help": false}},
	}}
	for line, want := range map[string]guard.Kind{
		"SET k v": guard.ConfirmWrite, "NEWCMD x": guard.ConfirmWrite, "OLDREAD x": guard.Allow, "HELLO2": guard.ConfirmWrite,
		"XGROUP CREATE s g $": guard.ConfirmWrite, "XGROUP HELP": guard.Allow, "XGROUP NEWSUB": guard.ConfirmWrite,
	} {
		if v := g.Classify(args(line)); v.Kind != want {
			t.Errorf("%q: %+v, want kind %v", line, v, want)
		}
	}
	// A name the built-in list does not know asks for COMMAND INFO, once, by name.
	v := g.Classify(args("Zznew l a"))
	if v.Kind != guard.NeedInfo || v.Lookup != "zznew" {
		t.Errorf("ZZNEW: %+v", v)
	}
	// The server may promote an unknown command to a write; it never demotes a
	// command the list knows as one (review S3: see review_test.go).
	g.Info["lpush"] = guard.Info{State: guard.InfoOK, Write: false}
	if v := g.Classify(args("LPUSH l a")); v.Kind != guard.ConfirmWrite {
		t.Errorf("a flag that says read must not demote LPUSH: %+v", v)
	}
}

func TestRAW8_BuiltInFallbackAndUnknownCommands(t *testing.T) {
	for line, want := range map[string]guard.Kind{
		"SET k v": guard.ConfirmWrite, "LPUSH l a": guard.ConfirmWrite, "EXPIRE k 1": guard.ConfirmWrite, "ZADD z 1 a": guard.ConfirmWrite,
		"XADD s * a b": guard.ConfirmWrite, "XGROUP CREATE s g $": guard.ConfirmWrite, "SORT l STORE d": guard.Refuse, "PUBLISH c m": guard.ConfirmWrite,
		"RESTORE k 0 x": guard.ConfirmWrite, "FLUSHFOO": guard.ConfirmWrite, "XGROUP NEWSUB": guard.ConfirmWrite, "OBJECT NEWSUB k": guard.Refuse,
		"XGROUP": guard.ConfirmWrite, "XGROUP CREATECONSUMER s g c": guard.ConfirmWrite, "XGROUP DELCONSUMER s g c": guard.ConfirmWrite,
		"XGROUP DESTROY s g": guard.ConfirmWrite, "XGROUP SETID s g $": guard.ConfirmWrite, "XGROUP HELP": guard.Allow,
		"GET_WRONG": guard.ConfirmWrite, "COPY a b": guard.ConfirmWrite, "SWAPDB 0 1": guard.ConfirmWrite, "MEMORY PURGE": guard.Refuse,
		"MGET a": guard.SizeCheck, "LLEN l": guard.Allow, "XINFO STREAM s": guard.Allow, "OBJECT ENCODING k": guard.Allow, "SORT_RO l": guard.Refuse, "LPOS l a": guard.SizeCheck,
	} {
		if v := classify(guard.Guard{}, line); v.Kind != want {
			t.Errorf("%q: %+v, want kind %v", line, v, want)
		}
	}
}

// The recorded list is Redis 7.4's `COMMAND LIST` with each command's write
// flag (testdata/commands.txt: `name write|read`). The fallback must agree
// with every line of it.
func TestRAW8_BuiltInListAgreesWithTheServersWriteFlags(t *testing.T) {
	for _, c := range loadCommands(t) {
		v := classify(guard.Guard{}, c.name)
		if c.write && v.Kind != guard.ConfirmWrite && v.Kind != guard.TypeBack && v.Kind != guard.Refuse {
			t.Errorf("%s is a write command but the fallback says %+v", c.name, v)
		}
		if !c.write && v.Kind == guard.ConfirmWrite && !containers[c.name] {
			t.Errorf("%s is a read command but the fallback says write", c.name)
		}
	}
}

func TestREAD2_ReadOnlyModeRefusesWrites(t *testing.T) {
	g := guard.Guard{ReadOnly: true}
	for _, line := range []string{"SET k v", "DEL k", "FLUSHDB", "FLUSHALL", "LPUSH l a", "FOO"} {
		v := classify(g, line)
		name, _, _ := strings.Cut(line, " ")
		if v.Kind != guard.Refuse || v.Reason != "read-only mode: "+name+" would change data" {
			t.Errorf("%q: %+v", line, v)
		}
	}
	for _, line := range []string{"GET k", "HGETALL h", "TTL k", "SCAN 0"} {
		if v := classify(g, line); v.Kind == guard.Refuse || v.Kind == guard.ConfirmWrite {
			t.Errorf("%q: %+v", line, v)
		}
	}
}

func TestRAW5_BoundedCallsKeepTheirBoundChecks(t *testing.T) {
	for _, line := range []string{
		"SCAN 0 COUNT 99999999", "scan 0 count 1000000", "HSCAN h 0 COUNT 1e9", "SCAN 0 COUNT 1001", "SCAN 0 COUNT 0",
		"SCAN 0 COUNT -1", "SCAN 0 COUNT", "SSCAN s 0 COUNT 5 COUNT 5000", "SCAN", "HSCAN h", "ZSCAN z",
		"MEMORY USAGE k SAMPLES 0", "MEMORY USAGE k SAMPLES", "MEMORY USAGE k SAMPLES 5000",
		"GETRANGE k 0 -1", "GETRANGE k 0", "GETRANGE k 0 x", "GETRANGE k 0 1000000", "GETRANGE k -5 -1",
	} {
		if v := classify(guard.Guard{}, line); v.Kind != guard.Refuse || v.Reason == "" {
			t.Errorf("%q: %+v, want Refuse with a reason", line, v)
		}
	}
	if r := classify(guard.Guard{}, "GETRANGE k 0 -1").Reason; !strings.Contains(r, "GETRANGE") {
		t.Errorf("GETRANGE reason = %q", r)
	}
	if r := classify(guard.Guard{}, "SCAN 0 COUNT 99999999").Reason; !strings.Contains(r, "COUNT") {
		t.Errorf("SCAN reason = %q", r)
	}
}

func TestVIEW2_WholeValueReadsAreSizeCheckedAndBounded(t *testing.T) {
	type sizedCase struct {
		line  string
		sizes []string // the size commands, one per element
		limit int64
		unit  string
		send  string
	}
	for _, c := range []sizedCase{
		{"GET k", []string{"STRLEN k"}, 64 << 10, "bytes", "GETRANGE k 0 65535"},
		{"get k", []string{"STRLEN k"}, 64 << 10, "bytes", "GETRANGE k 0 65535"},
		{"HGETALL h", []string{"HLEN h"}, 1000, "fields", "HSCAN h 0 COUNT 1000"},
		{"HKEYS h", []string{"HLEN h"}, 1000, "fields", "HSCAN h 0 COUNT 1000"},
		{"HVALS h", []string{"HLEN h"}, 1000, "fields", "HSCAN h 0 COUNT 1000"},
		{"SMEMBERS s", []string{"SCARD s"}, 1000, "members", "SSCAN s 0 COUNT 1000"},
		{"LRANGE l 0 -1", []string{"LLEN l"}, 1000, "items", "LRANGE l 0 999"},
		{"LRANGE l 5 100000", []string{"LLEN l"}, 1000, "items", "LRANGE l 5 1004"},
		{"LRANGE l -100000 -1", []string{"LLEN l"}, 1000, "items", "LRANGE l -100000 -99001"},
		{"ZRANGE z 0 -1", []string{"ZCARD z"}, 1000, "members", "ZRANGE z 0 999"},
		{"ZRANGE z 0 -1 WITHSCORES", []string{"ZCARD z"}, 1000, "members", "ZRANGE z 0 999 WITHSCORES"},
		{"ZREVRANGE z 0 -1", []string{"ZCARD z"}, 1000, "members", "ZREVRANGE z 0 999"},
		{"ZRANGE z -inf +inf BYSCORE", []string{"ZCARD z"}, 1000, "members", "ZRANGE z -inf +inf BYSCORE LIMIT 0 1000"},
		{"ZRANGEBYSCORE z -inf +inf LIMIT 0 -1", []string{"ZCARD z"}, 1000, "members", "ZRANGEBYSCORE z -inf +inf LIMIT 0 1000"},
		{"XRANGE s - +", []string{"XLEN s"}, 1000, "entries", "XRANGE s - + COUNT 1000"},
		{"XREVRANGE s + - COUNT 99999", []string{"XLEN s"}, 1000, "entries", "XREVRANGE s + - COUNT 1000"},
		{"HGET h f", []string{"HSTRLEN h f"}, 64 << 10, "bytes", "HGET h f"},
		{"HMGET h a b", []string{"HSTRLEN h a", "HSTRLEN h b"}, 64 << 10, "bytes", "HMGET h a b"},
		{"LINDEX l 0", []string{"MEMORY USAGE l SAMPLES 1"}, 64 << 10, "bytes", "LINDEX l 0"},
	} {
		v := classify(guard.Guard{}, c.line)
		if v.Kind != guard.SizeCheck || v.Check == nil {
			t.Errorf("%q: %+v, want SizeCheck", c.line, v)
			continue
		}
		var sizes []string
		for _, s := range v.Check.Cmds {
			sizes = append(sizes, strings.Join(s, " "))
		}
		if !slices.Equal(sizes, c.sizes) || v.Check.Limit != c.limit || v.Check.Unit != c.unit || send(v) != c.send {
			t.Errorf("%q: sizes %v limit %d unit %q send %q; want %v %d %q %q", c.line, sizes, v.Check.Limit, v.Check.Unit, send(v), c.sizes, c.limit, c.unit, c.send)
		}
		if v.Check.Key == "" {
			t.Errorf("%q: no key", c.line)
		}
	}
}

func TestVIEW2_NoUnboundedReadIsEverTheAnswerToAWholeValueRead(t *testing.T) {
	for _, line := range []string{"GET k", "HGETALL h", "HKEYS h", "HVALS h", "SMEMBERS s", "LRANGE l 0 -1", "ZRANGE z 0 -1", "XRANGE s - +"} {
		v := classify(guard.Guard{}, line)
		if got := strings.ToUpper(send(v)); got == strings.ToUpper(line) {
			t.Errorf("%q is sent as typed", line)
		}
	}
}

func TestVIEW2_NarrowRangesNeedNoCheck(t *testing.T) {
	for _, line := range []string{"LRANGE l 0 999", "LRANGE l 10 20", "ZRANGE z 0 5", "XRANGE s - + COUNT 10", "XRANGE s - + COUNT 1000", "ZRANGEBYSCORE z 0 1 LIMIT 0 10", "GETRANGE k 0 65535"} {
		if v := classify(guard.Guard{}, line); v.Kind != guard.Allow || v.Changed {
			t.Errorf("%q: %+v, want Allow as typed", line, v)
		}
	}
}

func TestVIEW2_ReadsWithAnUnboundableRangeAreRefused(t *testing.T) {
	if v := classify(guard.Guard{}, "LRANGE l -5 10000"); v.Kind != guard.Refuse {
		t.Errorf("negative start, positive end: %+v", v)
	}
}

func TestParseInfoReadsTheServersCommandInfoReply(t *testing.T) {
	entry := func(name string, flags ...any) []any {
		return []any{name, int64(-2), flags, int64(1), int64(1), int64(1), []any{}, []any{}, []any{}, []any{}}
	}
	type infoCase struct {
		reply any
		want  guard.Info
	}
	cases := []infoCase{
		{[]any{entry("set", "write", "denyoom")}, guard.Info{State: guard.InfoOK, Write: true}},
		{[]any{entry("get", "readonly", "fast")}, guard.Info{State: guard.InfoOK}},
		{[]any{nil}, guard.Info{State: guard.InfoUnknown}},
		{"garbage", guard.Info{State: guard.InfoUnavailable}},
		{nil, guard.Info{State: guard.InfoUnavailable}},
		{[]any{}, guard.Info{State: guard.InfoUnavailable}},
		{map[any]any{"x": "y"}, guard.Info{State: guard.InfoUnavailable}},
	}
	for i, c := range cases {
		got := guard.ParseInfo(c.reply)
		if got.State != c.want.State || got.Write != c.want.Write {
			t.Errorf("case %d: %+v, want %+v", i, got, c.want)
		}
	}
	container := entry("xgroup")
	container[9] = []any{entry("xgroup|create", "write"), entry("xgroup|help", "loading")}
	got := guard.ParseInfo([]any{container})
	if got.State != guard.InfoOK || got.Write || !got.Subs["create"] || got.Subs["help"] || len(got.Subs) != 2 {
		t.Errorf("container: %+v", got)
	}
	// RESP3 sends the flags as a set.
	if got := guard.ParseInfo([]any{[]any{"set", int64(-3), map[any]struct{}{"write": {}}, int64(1), int64(1), int64(1)}}); !got.Write {
		t.Errorf("flags as a set: %+v", got)
	}
}

// containers are bare names of commands with subcommands: with no subcommand
// the fallback cannot tell, so it confirms (a bare XGROUP is a write on 6.0).
var containers = map[string]bool{"OBJECT": true, "MEMORY": true, "XINFO": true, "PUBSUB": true}

type command struct {
	name  string
	write bool
}

// loadCommands reads testdata/commands.txt: `name write|read` per line.
func loadCommands(t *testing.T) []command {
	t.Helper()
	b, err := os.ReadFile("testdata/commands.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []command
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && !strings.HasPrefix(l, "#") {
			out = append(out, command{f[0], f[1] == "write"})
		}
	}
	if len(out) < 150 {
		t.Fatalf("only %d commands in the list", len(out))
	}
	return out
}
