package guard_test

import (
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/guard"
)

// B1: BLOCK is an option, found by position, never by scanning words: a group,
// consumer or key called "streams", "block" or "count" must neither hide a BLOCK nor invent one.
func TestRAW9_StreamBlockIsFoundByPosition(t *testing.T) {
	for _, line := range []string{
		"XREADGROUP GROUP g c BLOCK 0 STREAMS s >",
		"XREADGROUP GROUP streams block BLOCK 5 STREAMS k >",
		"XREADGROUP GROUP streams c COUNT 1 BLOCK 0 STREAMS s >",
		"XREADGROUP GROUP count block NOACK BLOCK 0 STREAMS s >",
		"xreadgroup group g c block 1 streams s >",
		"XREAD COUNT 1 BLOCK 0 STREAMS s $",
		"xread block 10 streams s $",
		"XREAD FOO STREAMS s 0", // an option tardis cannot read: refused, not guessed
		"XREAD COUNT STREAMS s 0",
		"XREADGROUP GROUP g STREAMS s >",
	} {
		if v := classify(guard.Guard{}, line); v.Kind != guard.Refuse {
			t.Errorf("%q: %+v, want Refuse", line, v)
		}
	}
	for line, want := range map[string]string{
		"XREADGROUP GROUP streams block COUNT 5 STREAMS block >": "XREADGROUP GROUP streams block COUNT 5 STREAMS block >",
		"XREADGROUP GROUP streams c STREAMS count >":             "XREADGROUP GROUP streams c COUNT 100 STREAMS count >",
		"XREADGROUP GROUP g c COUNT 100000 STREAMS s >":          "XREADGROUP GROUP g c COUNT 100 STREAMS s >",
		"XREADGROUP GROUP g c NOACK STREAMS s >":                 "XREADGROUP GROUP g c NOACK COUNT 100 STREAMS s >",
		"XREAD STREAMS block 0":                                  "XREAD COUNT 100 STREAMS block 0",
		"XREAD COUNT 100000 STREAMS s 0":                         "XREAD COUNT 100 STREAMS s 0",
		"XREAD COUNT 50 STREAMS s 0":                             "XREAD COUNT 50 STREAMS s 0",
	} {
		v := classify(guard.Guard{}, line)
		wantKind := guard.Allow
		if strings.HasPrefix(line, "XREADGROUP") {
			wantKind = guard.ConfirmWrite // it changes the pending list
		}
		if v.Kind != wantKind || send(v) != want || v.Changed != (want != line) {
			t.Errorf("%q: %+v (%s), want %v %q", line, v, send(v), wantKind, want)
		}
	}
}

// B2: a flags reply that is not understood is not "no write flag".
func TestRAW8_AnUnreadableFlagsReplyIsUnavailableNotARead(t *testing.T) {
	entry := func(flags any) any {
		return []any{[]any{"set", int64(-3), flags, int64(1), int64(1), int64(1)}}
	}
	for name, reply := range map[string]any{
		"flags are an integer":   entry(int64(3)),
		"flags are a string":     entry("write"),
		"flags are nil":          entry(nil),
		"flags are a float map":  entry(map[string]float64{"write": 1}),
		"entry is a number":      []any{int64(7)},
		"entry is too short":     []any{[]any{"set", int64(1)}},
		"two entries":            []any{[]any{}, []any{}},
		"a nested weird subs":    []any{[]any{"x", int64(1), []any{"readonly"}, int64(0), int64(0), int64(0), nil, nil, nil, "not a list"}},
		"flags with a bad item":  entry([]any{"write", struct{}{}}),
		"a struct as the reply":  struct{}{},
		"a bare string":          "OK",
		"a nested nil sub entry": []any{[]any{"x", int64(1), []any{"readonly"}, int64(0), int64(0), int64(0), nil, nil, nil, []any{nil}}},
	} {
		if got := guard.ParseInfo(reply); got.State != guard.InfoUnavailable || got.Write {
			t.Errorf("%s: %+v, want Unavailable", name, got)
		}
	}
	// And the built-in table decides: SET stays a write.
	g := guard.Guard{Info: map[string]guard.Info{"set": guard.ParseInfo(entry(int64(3)))}}
	if v := g.Classify(args("SET k v")); v.Kind != guard.ConfirmWrite {
		t.Errorf("SET with unreadable flags: %+v", v)
	}
}

// S3/S4: the server may promote an unknown command to a write, or refuse a
// blocking one; it never demotes a command the built-in list knows as a write.
func TestRAW8_TheServerNeverDemotesAKnownWrite(t *testing.T) {
	g := guard.Guard{Info: map[string]guard.Info{
		"set": {State: guard.InfoOK}, "lpush": {State: guard.InfoOK}, "xgroup": {State: guard.InfoOK, Subs: map[string]bool{"create": false}},
		"newcmd": {State: guard.InfoOK, Write: true}, "slowcmd": {State: guard.InfoOK, Blocking: true},
	}}
	for line, want := range map[string]guard.Kind{
		"SET k v": guard.ConfirmWrite, "LPUSH l a": guard.ConfirmWrite, "XGROUP CREATE s g $": guard.ConfirmWrite,
		"NEWCMD x": guard.ConfirmWrite, "SLOWCMD x": guard.Refuse,
	} {
		if v := g.Classify(args(line)); v.Kind != want {
			t.Errorf("%q: %+v, want %v", line, v, want)
		}
	}
	if v := g.Classify(args("SLOWCMD x")); !strings.Contains(v.Reason, "blocking") {
		t.Errorf("reason = %q", v.Reason)
	}
}

func TestRAW8_ABuiltInWriteNeedsNoLookup(t *testing.T) {
	if v := (guard.Guard{}).Classify(args("LPUSH l a")); v.Kind != guard.ConfirmWrite {
		t.Errorf("LPUSH: %+v", v)
	}
	if v := (guard.Guard{}).Classify(args("XGROUP CREATE s g $")); v.Kind != guard.ConfirmWrite {
		t.Errorf("XGROUP: %+v", v)
	}
}

func TestAC13_DelWithoutKeysIsRefused(t *testing.T) {
	for _, line := range []string{"DEL", "del"} {
		v := classify(guard.Guard{}, line)
		if v.Kind != guard.Refuse || v.Reason != "DEL needs at least one key" {
			t.Errorf("%q: %+v", line, v)
		}
	}
}

func TestRAW5_AnEmptyCommandSaysSo(t *testing.T) {
	if v := (guard.Guard{}).Classify(nil); v.Kind != guard.Refuse || v.Reason != "empty command" {
		t.Errorf("%+v", v)
	}
}

// B3: default-allow reads must not grow with the data or with a number typed.
func TestVIEW2_ReadsThatGrowWithDataOrACountAreRefused(t *testing.T) {
	for _, line := range []string{
		// counts
		"SRANDMEMBER s -100000", "SRANDMEMBER s 100000", "ZRANDMEMBER z -5000 WITHSCORES", "HRANDFIELD h -2000",
		"LPOS l x COUNT 0", "LPOS l x COUNT 5000", "LPOS l x COUNT",
		"XPENDING s g - + 100000", "XPENDING s g IDLE 5 - + 100000",
		// whole dumps
		"XINFO STREAM s FULL", "xinfo stream s full count 101", "XINFO STREAM s FULL COUNT 0", "XINFO STREAM s FULL COUNT x",
		"COMMAND", "COMMAND DOCS", "COMMAND INFO", "COMMAND LIST", "COMMAND LIST FILTERBY PATTERN *",
		"MEMORY DOCTOR", "MEMORY", "MEMORY PURGE", "OBJECT", "OBJECT HELP",
		// arity
		"OBJECT ENCODING k x", "OBJECT FREQ k k2", "OBJECT IDLETIME", "CLIENT ID x", "CLIENT GETNAME x", "CLIENT INFO x", "COMMAND COUNT x",
		"CLUSTER GETKEYSINSLOT 1 100000", "CLUSTER GETKEYSINSLOT 1",
		// O(N*M) and whole sorts
		"LCS a b", "STRALGO LCS KEYS a b", "SORT l", "SORT_RO l", "SORT l LIMIT 0 10", "LOLWUT VERSION 5 100 100",
		// too many keys to check
		"MGET " + strings.Repeat("k ", 21), "SUNION " + strings.Repeat("k ", 21),
		// numkeys that does not match, or is not a number
		"ZUNION x a b", "ZUNION 3 a b", "ZINTERCARD 0 a", "SINTERCARD 2 a", "ZUNIONSTORE d x a",
		// geo without a usable count
		"GEOSEARCH k FROMMEMBER m BYRADIUS 5 km COUNT 100000", "GEORADIUS_RO k 0 0 5 km COUNT 0",
	} {
		v := classify(guard.Guard{}, line)
		if v.Kind != guard.Refuse || v.Reason == "" {
			t.Errorf("%q: %+v, want Refuse with a reason", line, v)
		}
	}
	// Bounded counts and the plain forms still run.
	for _, line := range []string{
		"SRANDMEMBER s -5", "SRANDMEMBER s 1000", "ZRANDMEMBER z 10 WITHSCORES", "HRANDFIELD h -1000", "SRANDMEMBER s", "LPOS l x COUNT 3", "LPOS l x RANK 2 COUNT 1 MAXLEN 10",
		"XINFO STREAM s FULL COUNT 100", "XINFO STREAM s", "XINFO GROUPS s", "COMMAND INFO get", "COMMAND DOCS get set", "COMMAND COUNT", "COMMAND GETKEYS get k",
		"OBJECT ENCODING k", "CLIENT ID", "CLIENT GETNAME", "MEMORY STATS", "MEMORY USAGE k",
		"CLUSTER GETKEYSINSLOT 1 100", "XPENDING s g", "XPENDING s g - + 100", "PFCOUNT hll",
		"GEOSEARCH k FROMMEMBER m BYRADIUS 5 km COUNT 10", "TTL k",
	} {
		v := classify(guard.Guard{}, line)
		if v.Kind == guard.Refuse || v.Kind == guard.ConfirmWrite {
			t.Errorf("%q: %+v, want a read", line, v)
		}
	}
	if v := classify(guard.Guard{}, "GEOSEARCH k FROMMEMBER m BYRADIUS 5 km"); send(v) != "GEOSEARCH k FROMMEMBER m BYRADIUS 5 km COUNT 1000" || !v.Changed {
		t.Errorf("GEOSEARCH without COUNT: %+v", v)
	}
}

func TestVIEW2_MultiKeyAndWholeValueReadsAreSizeCheckedFirst(t *testing.T) {
	type c struct {
		line  string
		sizes []string
		limit int64
		unit  string
		after guard.Kind
		send  string
	}
	for _, tc := range []c{
		{"SUNION a b", []string{"SCARD a", "SCARD b"}, 1000, "members", guard.Allow, "SUNION a b"},
		{"SINTER a b", []string{"SCARD a", "SCARD b"}, 1000, "members", guard.Allow, "SINTER a b"},
		{"SDIFF a b c", []string{"SCARD a", "SCARD b", "SCARD c"}, 1000, "members", guard.Allow, "SDIFF a b c"},
		{"SINTERCARD 2 a b LIMIT 5", []string{"SCARD a", "SCARD b"}, 1000, "members", guard.Allow, "SINTERCARD 2 a b LIMIT 5"},
		{"SUNIONSTORE d a b", []string{"SCARD a", "SCARD b"}, 1000, "members", guard.ConfirmWrite, "SUNIONSTORE d a b"},
		{"SDIFFSTORE d a", []string{"SCARD a"}, 1000, "members", guard.ConfirmWrite, "SDIFFSTORE d a"},
		{"ZUNION 2 a b WITHSCORES", []string{"ZCARD a", "ZCARD b"}, 1000, "members", guard.Allow, "ZUNION 2 a b WITHSCORES"},
		{"ZINTER 2 a b", []string{"ZCARD a", "ZCARD b"}, 1000, "members", guard.Allow, "ZINTER 2 a b"},
		{"ZDIFF 2 a b", []string{"ZCARD a", "ZCARD b"}, 1000, "members", guard.Allow, "ZDIFF 2 a b"},
		{"ZINTERCARD 2 a b", []string{"ZCARD a", "ZCARD b"}, 1000, "members", guard.Allow, "ZINTERCARD 2 a b"},
		{"ZUNIONSTORE d 2 a b WEIGHTS 1 2", []string{"ZCARD a", "ZCARD b"}, 1000, "members", guard.ConfirmWrite, "ZUNIONSTORE d 2 a b WEIGHTS 1 2"},
		{"ZINTERSTORE d 1 a", []string{"ZCARD a"}, 1000, "members", guard.ConfirmWrite, "ZINTERSTORE d 1 a"},
		{"ZDIFFSTORE d 2 a b", []string{"ZCARD a", "ZCARD b"}, 1000, "members", guard.ConfirmWrite, "ZDIFFSTORE d 2 a b"},
		{"ZRANGESTORE d s 0 -1", []string{"ZCARD s"}, 1000, "members", guard.ConfirmWrite, "ZRANGESTORE d s 0 -1"},
		{"MGET a b", []string{"STRLEN a", "STRLEN b"}, 64 << 10, "bytes", guard.Allow, "MGET a b"},
		{"DUMP k", []string{"MEMORY USAGE k SAMPLES 1"}, 64 << 10, "bytes", guard.Allow, "DUMP k"},
		{"BITCOUNT k", []string{"STRLEN k"}, 64 << 10, "bytes", guard.Allow, "BITCOUNT k"},
		{"BITPOS k 1", []string{"STRLEN k"}, 64 << 10, "bytes", guard.Allow, "BITPOS k 1"},
		{"LPOS l x", []string{"LLEN l"}, 1000, "items", guard.Allow, "LPOS l x"},
	} {
		v := classify(guard.Guard{}, tc.line)
		if v.Kind != guard.SizeCheck || v.Check == nil {
			t.Errorf("%q: %+v, want SizeCheck", tc.line, v)
			continue
		}
		var sizes []string
		for _, s := range v.Check.Cmds {
			sizes = append(sizes, strings.Join(s, " "))
		}
		if strings.Join(sizes, "|") != strings.Join(tc.sizes, "|") || v.Check.Limit != tc.limit || v.Check.Unit != tc.unit || v.After != tc.after || send(v) != tc.send {
			t.Errorf("%q: sizes %v limit %d unit %q after %v send %q", tc.line, sizes, v.Check.Limit, v.Check.Unit, v.After, send(v))
		}
	}
	if v := classify(guard.Guard{ReadOnly: true}, "SUNIONSTORE d a b"); v.Kind != guard.Refuse || v.Reason != "read-only mode: this command would change data" {
		t.Errorf("read-only: %+v", v)
	}
}

// S1: the rewrites keep what the typed command meant.
func TestVIEW2_BoundedScansKeepTheShapeOfTheTypedReply(t *testing.T) {
	for line, want := range map[string]guard.Shape{
		"HGETALL h": guard.ShapeHGetAll, "HKEYS h": guard.ShapeHKeys, "HVALS h": guard.ShapeHVals, "SMEMBERS s": guard.ShapeSMembers,
	} {
		if v := classify(guard.Guard{}, line); v.Shape != want {
			t.Errorf("%q: shape %v, want %v", line, v.Shape, want)
		}
	}
	if v := classify(guard.Guard{}, "GET k"); v.Shape != guard.ShapeRaw || len(v.Check.Exists) == 0 || strings.Join(v.Check.Exists, " ") != "EXISTS k" {
		t.Errorf("GET: %+v", v)
	}
	for line, want := range map[string]string{
		"XRANGE s - +":                "XRANGE s - + COUNT 1000",
		"XREVRANGE s + - COUNT 99999": "XREVRANGE s + - COUNT 1000",
	} {
		if v := classify(guard.Guard{}, line); send(v) != want || v.Check == nil || v.Check.Limit != 1000 {
			t.Errorf("%q: %+v", line, v)
		}
	}
}
