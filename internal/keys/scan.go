package keys

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// loadPage runs one SCAN, then one pipeline of TYPE and TTL for its keys
// (KEYS-3), then, for string keys only, one GETRANGE to tell a HyperLogLog
// from a plain string. room caps how many keys are looked up.
func loadPage(ctx context.Context, ex executor.Executor, req scanReq) tea.Cmd {
	gen, cursor, room, auto, seen := req.gen, req.cursor, req.room, req.auto, req.seen
	return func() tea.Msg {
		var pinned *item
		var missing string
		// The first page of a filter that is one plain key name asks EXISTS
		// first (KEYS-11): the answer comes before the SCAN, which may take
		// many pages to reach the key.
		if name := req.filter.exact(); name != "" && cursor == "0" {
			res := ex.Do(ctx, executor.Cmd{Args: []any{"EXISTS", name}, Auto: auto})
			if res.Err != nil {
				if ctx.Err() != nil {
					return PageMsg{gen: gen, canceled: true}
				}
				return PageMsg{gen: gen, err: fmt.Errorf("EXISTS failed: %w", res.Err)}
			}
			if n, _ := res.Value.(int64); n > 0 {
				if it := describe(ctx, ex, []string{name}); len(it) == 1 {
					pinned = &it[0]
					seen = map[string]struct{}{name: {}} // SCAN will return it too
					for k := range req.seen {
						seen[k] = struct{}{}
					}
				}
			} else {
				missing = name
			}
		}
		var names []string
		for range maxEmptyPages {
			if ctx.Err() != nil {
				return PageMsg{gen: gen, canceled: true}
			}
			res := ex.Do(ctx, executor.Cmd{Args: req.filter.scanArgs(cursor), Auto: auto})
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
		if ctx.Err() != nil {
			return PageMsg{gen: gen, canceled: true}
		}
		sparse := len(names) == 0 && cursor != "0" // maxEmptyPages empty pages in a row
		names = unseen(names, seen)
		if pinned != nil {
			room-- // the pinned key takes one place
		}
		if len(names) > room {
			names = names[:max(0, room)]
		}
		return PageMsg{gen: gen, cursor: cursor, items: describe(ctx, ex, names), sparse: sparse, pinned: pinned, missing: missing}
	}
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

func describe(ctx context.Context, ex executor.Executor, names []string) []item {
	if len(names) == 0 {
		return nil
	}
	cmds := make([]executor.Cmd, 0, 2*len(names))
	for _, n := range names {
		cmds = append(cmds, executor.Cmd{Args: []any{"TYPE", n}, Auto: true}, executor.Cmd{Args: []any{"TTL", n}, Auto: true})
	}
	res := ex.Pipeline(ctx, cmds)
	items := make([]item, len(names))
	for i, n := range names {
		it := item{name: n}
		if r := res[2*i]; r.Err == nil {
			it.typ = fmt.Sprint(r.Value)
			it.unsupported = !supported[it.typ]
		}
		if r := res[2*i+1]; r.Err == nil {
			if secs, ok := r.Value.(int64); ok {
				it.ttl, it.ttlKnown = secs, true
			}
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
