package testkit

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// Keyspace is a scripted database for tests that list keys. Install makes a
// Fake answer SCAN (paged over Names, with MATCH and TYPE applied to each page
// as Redis does), EXISTS, TYPE, TTL and GETRANGE from it, and the writes UNLINK,
// EXPIRE, PERSIST, RENAMENX and RENAME (keyspace_write.go). The fields may be
// changed after Install: the replies read them on every command.
type Keyspace struct {
	Names []string
	Types map[string]string // default "string"; "none" is what TYPE says of a gone key
	TTLs  map[string]int64  // default -1
	HLL   map[string]bool   // string keys that hold a HyperLogLog
	// Values are the bytes of string keys, for GET, STRLEN and GETRANGE. A key
	// without an entry here keeps GETRANGE's older canned answer ("abc").
	Values map[string]string
	Dups   bool // every page repeats the previous page's last key
	// Hashes and Sets are the elements of hash and set keys, in the order
	// HSCAN and SSCAN walk them. A key listed here has the type hash or set
	// unless Types says otherwise. DupElems makes every HSCAN/SSCAN page repeat
	// the previous page's last element, as a real server may.
	Hashes   map[string][]Field
	Sets     map[string][]string
	DupElems bool
	// Lists and ZSets are the elements of list and sorted set keys, in index
	// and rank order, for LLEN/LRANGE and ZCARD/ZRANGE ... WITHSCORES. ZPairs
	// makes ZRANGE ... WITHSCORES answer a list of [member, score] pairs with
	// float64 scores, as a RESP3 connection does, instead of the flat RESP2
	// reply.
	Lists  map[string][]string
	ZSets  map[string][]ZMember
	ZPairs bool
	// Streams are the entries of stream keys, oldest first, for XLEN, XRANGE
	// and XREVRANGE (keyspace_stream.go).
	Streams map[string][]StreamEntry
	// ScanCap, when set, is the most elements a HSCAN/SSCAN page returns
	// whatever COUNT says (COUNT is only a hint).
	ScanCap int
	// Whole makes HSCAN/SSCAN answer every element in one reply with cursor
	// 0, whatever COUNT says: what a server does for a listpack or intset
	// encoding.
	Whole bool
	// A sparse key: cursors in [StallFrom, StallUntil) answer an empty page
	// and the next cursor, as a hashtable can for a long stretch. Zero
	// StallUntil turns it off.
	StallFrom, StallUntil int
}

// Field is one field and value of a hash in Keyspace.Hashes.
type Field struct{ Name, Value string }

// ZMember is one member and score (as the server writes it) of a sorted set
// in Keyspace.ZSets.
type ZMember struct{ Member, Score string }

// TypeOf is the type TYPE answers for name.
func (k *Keyspace) TypeOf(name string) string {
	if t, ok := k.Types[name]; ok {
		return t
	}
	if _, ok := k.Hashes[name]; ok {
		return "hash"
	}
	if _, ok := k.Sets[name]; ok {
		return "set"
	}
	if _, ok := k.Lists[name]; ok {
		return "list"
	}
	if _, ok := k.ZSets[name]; ok {
		return "zset"
	}
	if _, ok := k.Streams[name]; ok {
		return "stream"
	}
	return "string"
}

// Install scripts f's SCAN, EXISTS, TYPE, TTL, GETRANGE, HLEN, HSCAN, SCARD,
// SSCAN, LLEN, LRANGE, ZCARD and ZRANGE. HGETALL and SMEMBERS are not
// scripted: a read that sends them gets the fake's "no scripted reply" error,
// and tests assert they never go.
func (k *Keyspace) Install(f *executor.Fake) {
	f.ScriptFunc("HLEN", func(args []any) executor.Reply {
		return executor.Reply{Value: int64(len(k.Hashes[fmt.Sprint(args[1])]))}
	})
	f.ScriptFunc("SCARD", func(args []any) executor.Reply {
		return executor.Reply{Value: int64(len(k.Sets[fmt.Sprint(args[1])]))}
	})
	f.ScriptFunc("HSCAN", func(args []any) executor.Reply {
		h := k.Hashes[fmt.Sprint(args[1])]
		return k.scanElems(args, len(h), func(i int) []any { return []any{h[i].Name, h[i].Value} })
	})
	f.ScriptFunc("SSCAN", func(args []any) executor.Reply {
		s := k.Sets[fmt.Sprint(args[1])]
		return k.scanElems(args, len(s), func(i int) []any { return []any{s[i]} })
	})
	f.ScriptFunc("LLEN", func(args []any) executor.Reply {
		return executor.Reply{Value: int64(len(k.Lists[fmt.Sprint(args[1])]))}
	})
	f.ScriptFunc("ZCARD", func(args []any) executor.Reply {
		return executor.Reply{Value: int64(len(k.ZSets[fmt.Sprint(args[1])]))}
	})
	f.ScriptFunc("LRANGE", func(args []any) executor.Reply {
		l := k.Lists[fmt.Sprint(args[1])]
		lo, hi := rangeBounds(args, len(l))
		out := []any{}
		for i := lo; i < hi; i++ {
			out = append(out, l[i])
		}
		return executor.Reply{Value: out}
	})
	f.ScriptFunc("ZRANGE", func(args []any) executor.Reply {
		z := k.ZSets[fmt.Sprint(args[1])]
		lo, hi := rangeBounds(args, len(z))
		withScores := len(args) > 4 && strings.EqualFold(fmt.Sprint(args[4]), "WITHSCORES")
		out := []any{}
		for i := lo; i < hi; i++ {
			switch {
			case !withScores:
				out = append(out, z[i].Member)
			case k.ZPairs:
				score, _ := strconv.ParseFloat(z[i].Score, 64)
				out = append(out, []any{z[i].Member, score})
			default:
				out = append(out, z[i].Member, z[i].Score)
			}
		}
		return executor.Reply{Value: out}
	})
	k.installStreams(f)
	f.ScriptFunc("SCAN", k.scan)
	f.ScriptFunc("EXISTS", func(args []any) executor.Reply {
		if name := fmt.Sprint(args[1]); slices.Contains(k.Names, name) && k.Types[name] != "none" {
			return executor.Reply{Value: int64(1)}
		}
		return executor.Reply{Value: int64(0)}
	})
	f.ScriptFunc("TYPE", func(args []any) executor.Reply {
		return executor.Reply{Value: k.TypeOf(fmt.Sprint(args[1]))}
	})
	f.ScriptFunc("TTL", func(args []any) executor.Reply {
		if t, ok := k.TTLs[fmt.Sprint(args[1])]; ok {
			return executor.Reply{Value: t}
		}
		return executor.Reply{Value: int64(-1)}
	})
	f.ScriptFunc("GETRANGE", func(args []any) executor.Reply {
		name := fmt.Sprint(args[1])
		if v, ok := k.Values[name]; ok {
			start, _ := strconv.Atoi(fmt.Sprint(args[2]))
			end, _ := strconv.Atoi(fmt.Sprint(args[3]))
			return executor.Reply{Value: getRange(v, start, end)}
		}
		if k.Types[name] == "none" {
			return executor.Reply{Value: ""} // a gone key
		}
		if k.HLL[name] {
			return executor.Reply{Value: "HYLL"}
		}
		return executor.Reply{Value: "abc"}
	})
	// A string key with no entry in Values is the empty string (GET "", STRLEN 0).
	f.ScriptFunc("GET", func(args []any) executor.Reply {
		name := fmt.Sprint(args[1])
		if k.TypeOf(name) == "none" {
			return executor.Reply{} // nil bulk reply
		}
		return executor.Reply{Value: k.Values[name]}
	})
	f.ScriptFunc("STRLEN", func(args []any) executor.Reply {
		return executor.Reply{Value: int64(len(k.Values[fmt.Sprint(args[1])]))}
	})
	k.installWrites(f)
}

// rangeBounds is LRANGE's and ZRANGE's [start, stop] of args[2], args[3] on a
// key of n elements, as the half-open [lo, hi) it selects: both ends are
// inclusive, negative ones count from the end, and both are clamped.
func rangeBounds(args []any, n int) (lo, hi int) {
	start, _ := strconv.Atoi(fmt.Sprint(args[2]))
	stop, _ := strconv.Atoi(fmt.Sprint(args[3]))
	if start < 0 {
		start = max(0, n+start)
	}
	if stop < 0 {
		stop = n + stop
	}
	stop = min(stop, n-1)
	if start > stop {
		return 0, 0
	}
	return start, stop + 1
}

// getRange is GETRANGE's slice: start and end are inclusive, negative ones
// count from the end, and both are clamped to the string.
func getRange(s string, start, end int) string {
	n := len(s)
	if start < 0 {
		start = max(0, n+start)
	}
	if end < 0 {
		end = n + end
	}
	end = min(end, n-1)
	if n == 0 || start > end {
		return ""
	}
	return s[start : end+1]
}

// scan answers SCAN cursor [MATCH p] [COUNT n] [TYPE t]: the cursor is an
// index into Names, and a page is the next COUNT names that pass MATCH/TYPE
// (possibly none, as on a real server).
func (k *Keyspace) scan(args []any) executor.Reply {
	cur, _ := strconv.Atoi(fmt.Sprint(args[1]))
	count, match, typ := 10, "", ""
	for i := 2; i+1 < len(args); i += 2 {
		switch fmt.Sprint(args[i]) {
		case "COUNT":
			count, _ = strconv.Atoi(fmt.Sprint(args[i+1]))
		case "MATCH":
			match = fmt.Sprint(args[i+1])
		case "TYPE":
			typ = fmt.Sprint(args[i+1])
		}
	}
	end := min(cur+count, len(k.Names))
	page := []any{}
	if k.Dups && cur > 0 {
		page = append(page, k.Names[cur-1])
	}
	for _, n := range k.Names[cur:end] {
		if (typ == "" || k.TypeOf(n) == typ) && (match == "" || Glob(match, n)) {
			page = append(page, n)
		}
	}
	next := "0"
	if end < len(k.Names) {
		next = strconv.Itoa(end)
	}
	return executor.Reply{Value: []any{next, page}}
}

// scanElems answers HSCAN/SSCAN key cursor [COUNT n]: the cursor is an index
// into the elements, a page is the next COUNT of them (at least one, as a real
// server's listpack and hashtable replies are), flattened as field, value,
// field, value for a hash. With DupElems a page repeats the previous page's
// last element. Cursor 0 comes back at the end.
func (k *Keyspace) scanElems(args []any, n int, elem func(i int) []any) executor.Reply {
	cur, _ := strconv.Atoi(fmt.Sprint(args[2]))
	count := 10
	for i := 3; i+1 < len(args); i += 2 {
		if fmt.Sprint(args[i]) == "COUNT" {
			count, _ = strconv.Atoi(fmt.Sprint(args[i+1]))
		}
	}
	if k.ScanCap > 0 {
		count = min(count, k.ScanCap)
	}
	if k.Whole {
		count = n
	}
	if k.StallUntil > 0 && cur >= k.StallFrom && cur < k.StallUntil {
		return executor.Reply{Value: []any{strconv.Itoa(cur + 1), []any{}}}
	}
	end := min(cur+max(count, 1), n)
	page := []any{}
	if k.DupElems && cur > 0 && cur <= n {
		page = append(page, elem(cur-1)...)
	}
	for i := cur; i < end; i++ {
		page = append(page, elem(i)...)
	}
	next := "0"
	if end < n {
		next = strconv.Itoa(end)
	}
	return executor.Reply{Value: []any{next, page}}
}
