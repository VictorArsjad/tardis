package testkit

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// Keyspace is a scripted database for tests that list keys. Install makes a
// Fake answer SCAN (paged over Names, with MATCH and TYPE applied to each page
// as Redis does), EXISTS, TYPE, TTL and GETRANGE from it. The fields may be
// changed after Install: the replies read them on every command.
type Keyspace struct {
	Names []string
	Types map[string]string // default "string"; "none" is what TYPE says of a gone key
	TTLs  map[string]int64  // default -1
	HLL   map[string]bool   // string keys that hold a HyperLogLog
	Dups  bool              // every page repeats the previous page's last key
}

// TypeOf is the type TYPE answers for name.
func (k *Keyspace) TypeOf(name string) string {
	if t, ok := k.Types[name]; ok {
		return t
	}
	return "string"
}

// Install scripts f's SCAN, EXISTS, TYPE, TTL and GETRANGE.
func (k *Keyspace) Install(f *executor.Fake) {
	f.ScriptFunc("SCAN", k.scan)
	f.ScriptFunc("EXISTS", func(args []any) executor.Reply {
		if slices.Contains(k.Names, fmt.Sprint(args[1])) {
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
		if k.HLL[fmt.Sprint(args[1])] {
			return executor.Reply{Value: "HYLL"}
		}
		return executor.Reply{Value: "abc"}
	})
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
