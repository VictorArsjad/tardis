package keys

import (
	"context"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/executor"
)

// loadPage runs one SCAN, then one pipeline of TYPE and TTL for its keys
// (KEYS-3), then, for string keys only, one GETRANGE to tell a HyperLogLog
// from a plain string. room caps how many keys are looked up.
func loadPage(ctx context.Context, ex executor.Executor, req scanReq) tea.Cmd {
	gen, cursor, room, auto, seen := req.gen, req.cursor, req.room, req.auto, req.seen
	return func() tea.Msg {
		// Only the first page of a walk asks about an exact name (KEYS-11): the
		// answer must not wait for a SCAN that may need many pages to find it.
		var exact exactResult
		if cursor == "0" {
			var err error
			if exact, err = lookupExact(ctx, ex, req.caps, req.filter, auto); err != nil {
				return failed(ctx, gen, err)
			}
		}
		var names []string
		for range maxEmptyPages {
			res, stop := doOrStop(ctx, ex, executor.Cmd{Args: req.filter.scanArgs(cursor), Auto: auto})
			if stop {
				return PageMsg{gen: gen, canceled: true}
			}
			if res.Err != nil {
				return PageMsg{gen: gen, err: fmt.Errorf("SCAN failed: %w", res.Err)}
			}
			next, got, err := parseScan(res.Value)
			if err != nil {
				return PageMsg{gen: gen, err: fmt.Errorf("SCAN failed: %w", err)}
			}
			cursor, names = next, got
			if len(names) > 0 || cursor == "0" {
				break
			}
		}
		sparse := len(names) == 0 && cursor != "0" // maxEmptyPages empty pages in a row
		names = unseen(names, seen)
		if exact.kind == exactPinned {
			// The pin is listed first and SCAN may return it too; it also takes
			// one of the room.
			names = slices.DeleteFunc(names, func(n string) bool { return n == exact.it.name })
			room--
		}
		if len(names) > room {
			names = names[:max(0, room)]
		}
		return PageMsg{gen: gen, cursor: cursor, items: describe(ctx, ex, req.caps, names), sparse: sparse, exact: exact}
	}
}

// doOrStop runs c; stop reports that the walk was canceled meanwhile, in which
// case the result is to be ignored (a canceled call fails with the context's
// error, which is not the server's).
func doOrStop(ctx context.Context, ex executor.Executor, c executor.Cmd) (res executor.Result, stop bool) {
	if ctx.Err() != nil {
		return res, true
	}
	res = ex.Do(ctx, c)
	return res, ctx.Err() != nil
}

// failed is the page for err, or the canceled page if the walk was stopped.
func failed(ctx context.Context, gen int, err error) PageMsg {
	if ctx.Err() != nil {
		return PageMsg{gen: gen, canceled: true}
	}
	return PageMsg{gen: gen, err: err}
}

// exactKind says what EXISTS found for an exact key name.
type exactKind int

const (
	exactNone      exactKind = iota // the filter is not one plain name
	exactPinned                     // the key exists: pin it at the top
	exactMissing                    // EXISTS 0, or the key was gone by TYPE
	exactWrongType                  // exists, but not the type: term's type
)

// exactResult is the outcome of the exact-name lookup; it holds the key's name
// and, for exactPinned and exactWrongType, its TYPE and TTL.
type exactResult struct {
	kind exactKind
	it   item
}

// lookupExact asks EXISTS about the filter's exact name, if it has one and then
// TYPE and TTL of the key in one pipeline. A key that EXISTS finds but TYPE
// calls "none" (or cannot answer for) was deleted in between: it is missing.
func lookupExact(ctx context.Context, ex executor.Executor, reg *caps.Registry, f filter, auto bool) (exactResult, error) {
	name := f.exact()
	if name == "" || !reg.Available(caps.Exists) || !reg.Available(caps.Type) { // no pin where the server refuses EXISTS or TYPE (CAP-1): the SCAN still finds the key
		return exactResult{}, nil
	}
	res, stop := doOrStop(ctx, ex, executor.Cmd{Args: []any{"EXISTS", name}, Auto: auto})
	switch {
	case stop:
		return exactResult{}, ctx.Err()
	case res.Record.Denied(): // refused just now: the registry says so, and the SCAN goes on
		return exactResult{}, nil
	case res.Err != nil:
		return exactResult{}, fmt.Errorf("EXISTS failed: %w", res.Err)
	}
	if n, _ := res.Value.(int64); n == 0 {
		return exactResult{kind: exactMissing, it: item{name: name}}, nil
	}
	it := describe(ctx, ex, reg, []string{name})[0]
	switch {
	case it.typeFailed: // TYPE was refused by the server: the type is unknown, which is not "missing"; the SCAN still lists the key
		return exactResult{}, nil
	case it.typ == "" || it.typ == "none":
		return exactResult{kind: exactMissing, it: item{name: name}}, nil
	case f.typ != "" && it.typ != f.typ:
		return exactResult{kind: exactWrongType, it: it}, nil
	}
	return exactResult{kind: exactPinned, it: it}, nil
}

func parseScan(v any) (cursor string, names []string, err error) {
	top, ok := v.([]any)
	if !ok || len(top) != 2 {
		return "", nil, fmt.Errorf("unexpected SCAN reply %v", v)
	}
	cursor = fmt.Sprint(top[0])
	switch ks := top[1].(type) {
	case []any:
		for _, k := range ks {
			names = append(names, fmt.Sprint(k))
		}
	case []string:
		names = ks
	default:
		return "", nil, fmt.Errorf("unexpected SCAN keys %v", top[1])
	}
	return cursor, names, nil
}

func describe(ctx context.Context, ex executor.Executor, reg *caps.Registry, names []string) []item {
	if len(names) == 0 {
		return nil
	}
	// TYPE and TTL the server refused are left out: the column shows "?" and
	// the call is not repeated for every key of every page (CAP-1).
	typed, timed := reg.Available(caps.Type), reg.Available(caps.TTL)
	cmds := make([]executor.Cmd, 0, 2*len(names))
	for _, n := range names {
		if typed {
			cmds = append(cmds, executor.Cmd{Args: []any{"TYPE", n}, Auto: true})
		}
		if timed {
			cmds = append(cmds, executor.Cmd{Args: []any{"TTL", n}, Auto: true})
		}
	}
	var res []executor.Result
	if len(cmds) > 0 {
		res = ex.Pipeline(ctx, cmds)
	}
	items := make([]item, len(names))
	next := 0
	for i, n := range names {
		it := item{name: n, typeFailed: !typed}
		if typed {
			if r := res[next]; r.Err == nil {
				it.typ = fmt.Sprint(r.Value)
				it.unsupported = !supported[it.typ]
			} else if r.Record.Denied() {
				it.typeFailed = true
			}
			next++
		}
		if timed {
			if r := res[next]; r.Err == nil {
				if secs, ok := r.Value.(int64); ok {
					it.ttl, it.ttlKnown = secs, true
				}
			}
			next++
		}
		items[i] = it
	}
	probeHLL(ctx, ex, items)
	return items
}

// hllMagic starts every HyperLogLog value ("HYLL"); TYPE calls them "string".
const hllMagic = "HYLL"

// probeHLL marks the HyperLogLog keys among items as unsupported (AC-9). It
// reads the first 4 bytes of each string key in a pipeline of its own: GETRANGE
// on a key of another type fails with WRONGTYPE, so it may only be sent after
// TYPE has said "string". Hence the second round trip per page.
func probeHLL(ctx context.Context, ex executor.Executor, items []item) {
	var strs []*item
	var cmds []executor.Cmd
	for i := range items {
		if items[i].typ == "string" {
			strs = append(strs, &items[i])
			cmds = append(cmds, executor.Cmd{Args: []any{"GETRANGE", items[i].name, 0, len(hllMagic) - 1}, Auto: true})
		}
	}
	if len(cmds) == 0 {
		return
	}
	for j, r := range ex.Pipeline(ctx, cmds) {
		if r.Err == nil && fmt.Sprint(r.Value) == hllMagic {
			strs[j].unsupported = true
		}
	}
}

// unseen drops the names already in the list (SCAN may repeat a key), so a
// repeat costs no TYPE or TTL. seen is only read: while a page loads, nothing
// else writes it (restart swaps in a new map).
func unseen(names []string, seen map[string]struct{}) []string {
	out := names[:0:0]
	for _, n := range names {
		if _, dup := seen[n]; !dup {
			out = append(out, n)
		}
	}
	return out
}
