package value

import (
	"context"
	"fmt"
	"math"
	"strconv"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// A list and a sorted set are read by position: LRANGE or ZRANGE over
// [start, start+count-1], never 0 -1 (VIEW-5, VIEW-7, VIEW-2). A window is
// one such range; m replaces it with the range after it, so one window is
// held however long the key is.
//
// The bounds, as for the *SCAN types (see scanSpec): a window holds at most
// rangeCount rows and windowBytes of element bytes. A reply is as large as
// the range asked for makes it, so once a reply's elements average more than
// bigElement bytes, the following windows ask for lowCount elements. When a
// reply holds more bytes than the budget, the window keeps the elements that
// fit (at least one) and drops the rest; the next window starts right after
// the last one kept, so m never skips an element.
//
// The size in the title (LLEN, ZCARD) is as of the open. Windows are
// positions: if elements are pushed or removed while the user pages, a row can
// show twice or be missed, and a window that finds nothing past the end says
// "end of value". The first window finding nothing while the size says there
// is something means the key is gone.
const rangeCount = 1000

// rangeSpec is what differs between the types read by position.
type rangeSpec struct {
	sizeCmd    string // LLEN, ZCARD
	readCmd    string // LRANGE, ZRANGE
	withScores bool   // ZRANGE ... WITHSCORES: the reply is member, score, ...
	header     []string
	isValue    []bool
	right      []bool
}

var (
	// A list: INDEX is the element's real index in the list (start+i), ITEM
	// its value. The index is the identity of the element: whole, plain text.
	listSpec = rangeSpec{"LLEN", "LRANGE", false, []string{"INDEX", "ITEM"}, []bool{false, true}, []bool{true, false}}
	// A sorted set in rank order: MEMBER is the identity (whole, and shown in
	// a format), SCORE a plain column.
	zsetSpec = rangeSpec{"ZCARD", "ZRANGE", true, []string{"MEMBER", "SCORE"}, []bool{true, false}, []bool{false, true}}
)

// openList reads LLEN, then the first LRANGE window (VIEW-5). The window's
// rows are INDEX and ITEM.
func openList(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	return listSpec.open(ctx, exec, key)
}

// openZSet reads ZCARD, then the first ZRANGE window (VIEW-7). The window's
// rows are MEMBER and SCORE, in rank order.
func openZSet(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	return zsetSpec.open(ctx, exec, key)
}

func (sp rangeSpec) open(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	size, err := sizeOf(ctx, exec, sp.sizeCmd, key)
	if err != nil {
		return nil, err
	}
	if size == 0 {
		return nil, errVanished
	}
	w, err := sp.window(ctx, exec, key, 0, size, rangeCount)
	switch {
	case err == ErrEnd:
		return nil, errVanished // the key was there for the size and gone for the read
	case err != nil:
		return nil, err
	}
	return w, nil
}

// window reads count elements from index start. ErrEnd means there were none.
func (sp rangeSpec) window(ctx context.Context, exec executor.Executor, key string, start int, size int64, count int) (rowWindow, error) {
	args := []any{sp.readCmd, key, start, start + count - 1}
	if sp.withScores {
		args = append(args, "WITHSCORES")
	}
	r := exec.Do(ctx, executor.Cmd{Args: args})
	if r.Err != nil {
		return rowWindow{}, r.Err
	}
	elems, err := sp.parse(r.Value)
	if err != nil {
		return rowWindow{}, err
	}
	if len(elems) == 0 {
		return rowWindow{}, ErrEnd
	}
	rows := make([][]cell, 0, len(elems))
	held := 0
	for i, e := range elems {
		n := valueLen(e[0])
		if len(e) > 1 {
			n += valueLen(e[1])
		}
		if len(rows) > 0 && held+n > windowBytes {
			break // the budget: the rest is for the next window
		}
		held += n
		rows = append(rows, sp.row(start+i, e))
	}
	if len(elems) > 0 && held/len(rows) > bigElement {
		count = lowCount
	}
	w := rowWindow{
		label:   fmt.Sprintf("%s %d", sp.sizeCmd, size),
		offset:  start,
		header:  sp.header,
		isValue: sp.isValue,
		right:   sp.right,
		rows:    rows,
	}
	kept := len(rows)
	if kept < len(elems) || (len(elems) >= count && int64(start+kept) < size) {
		at, low := start+kept, count
		w.next = func(ctx context.Context, exec executor.Executor, key string) (rowWindow, error) {
			return sp.window(ctx, exec, key, at, size, low)
		}
	}
	return w, nil
}

// row is one element's cells. A list's INDEX and a zset's MEMBER are whole;
// the rest is cut as any value cell is.
func (sp rangeSpec) row(index int, e []any) []cell {
	if !sp.withScores {
		return []cell{{b: strconv.AppendInt(nil, int64(index), 10), complete: true}, newCell(e[0])}
	}
	return []cell{{b: bytesOf(e[0]), complete: true}, {b: scoreBytes(e[1]), complete: true}}
}

// parse splits a LRANGE or ZRANGE ... WITHSCORES reply into elements: one
// item for a list, member and score for a sorted set. Over RESP2 a sorted
// set's reply is flat (member, score, ...) over RESP2, which is what tardis
// speaks, and a list of pairs over RESP3.
func (sp rangeSpec) parse(v any) ([][]any, error) {
	items, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("unexpected %s reply %v", sp.readCmd, v)
	}
	if !sp.withScores {
		out := make([][]any, len(items))
		for i, it := range items {
			out[i] = []any{it}
		}
		return out, nil
	}
	if len(items) > 0 {
		if _, nested := items[0].([]any); nested {
			out := make([][]any, len(items))
			for i, it := range items {
				pair, ok := it.([]any)
				if !ok || len(pair) != 2 {
					return nil, fmt.Errorf("unexpected %s element %v", sp.readCmd, it)
				}
				out[i] = pair
			}
			return out, nil
		}
	}
	if len(items)%2 != 0 {
		return nil, fmt.Errorf("unexpected %s reply of %d items", sp.readCmd, len(items))
	}
	out := make([][]any, len(items)/2)
	for i := range out {
		out[i] = items[2*i : 2*i+2]
	}
	return out, nil
}

// scoreBytes is a score as the server wrote it: the connection speaks RESP2
// (connection.Options), where it is already text, and that text is kept
// verbatim. A float64 arrives only from a RESP3 connection, which tardis does
// not open; it is the fallback, and approximate: the shortest text that reads
// back as the same double (strconv 'g'), with inf and -inf as Redis spells
// them. It may differ from what the server would have written.
func scoreBytes(v any) []byte {
	f, ok := v.(float64)
	if !ok {
		return bytesOf(v)
	}
	switch {
	case math.IsInf(f, 1):
		return []byte("inf")
	case math.IsInf(f, -1):
		return []byte("-inf")
	}
	return strconv.AppendFloat(nil, f, 'g', -1, 64)
}
