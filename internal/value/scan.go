package value

import (
	"context"
	"errors"
	"fmt"

	"github.com/VictorArsjad/tardis/internal/executor"
)

const (
	// scanCount is the COUNT of every HSCAN and SSCAN, and the number of
	// elements a window is about: a window ends once it holds this many.
	// A key of this size or less is read whole (VIEW-4, VIEW-6).
	scanCount = 1000
	// maxScanReplies bounds the replies one window follows: a sparse
	// structure may answer with few or no elements for a long while.
	maxScanReplies = 1000
)

// scanSpec is what differs between the types read with a *SCAN command.
type scanSpec struct {
	sizeCmd string // HLEN, SCARD
	scanCmd string // HSCAN, SSCAN
	perElem int    // reply items per element: 2 for field and value, 1 for a member
	header  []string
	isValue []bool
}

var (
	hashSpec = scanSpec{"HLEN", "HSCAN", 2, []string{"FIELD", "VALUE"}, []bool{false, true}}
	setSpec  = scanSpec{"SCARD", "SSCAN", 1, []string{"MEMBER"}, []bool{true}}
)

// open reads the size first, then the first window. The elements are never
// asked for in one go: a window is a few *SCAN replies of COUNT scanCount, and
// m reads the next one (ADR-0003).
func (sp scanSpec) open(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	n := exec.Do(ctx, executor.Cmd{Args: []any{sp.sizeCmd, key}})
	if n.Err != nil {
		return nil, n.Err
	}
	size, _ := n.Value.(int64)
	if size == 0 {
		return nil, errVanished
	}
	w, err := sp.window(ctx, exec, key, "0", 0, size)
	switch {
	case errors.Is(err, ErrEnd):
		return nil, errVanished // the key was there for the size and gone for the scan
	case err != nil:
		return nil, err
	}
	return w, nil
}

// window reads from cursor until it holds scanCount elements or the cursor
// comes back 0. offset is how many elements the windows before it held. An
// element a *SCAN reply repeats (it may) is kept once. ErrEnd means nothing
// was left to read.
func (sp scanSpec) window(ctx context.Context, exec executor.Executor, key, cursor string, offset int, size int64) (rowWindow, error) {
	var rows [][]cell
	seen := map[string]struct{}{}
	for replies := 0; ; replies++ {
		if replies == maxScanReplies {
			return rowWindow{}, fmt.Errorf("%s returned %d replies without filling a window", sp.scanCmd, replies)
		}
		r := exec.Do(ctx, executor.Cmd{Args: []any{sp.scanCmd, key, cursor, "COUNT", scanCount}})
		if r.Err != nil {
			return rowWindow{}, r.Err
		}
		next, items, err := parseScanReply(sp.scanCmd, r.Value)
		if err != nil {
			return rowWindow{}, err
		}
		for i := 0; i+sp.perElem <= len(items); i += sp.perElem {
			id := string(bytesOf(items[i]))
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			row := make([]cell, sp.perElem)
			for j := range row {
				row[j] = newCell(items[i+j])
			}
			rows = append(rows, row)
		}
		cursor = next
		if cursor == "0" || len(rows) >= scanCount {
			break
		}
	}
	if len(rows) == 0 {
		return rowWindow{}, ErrEnd
	}
	w := rowWindow{label: fmt.Sprintf("%s %d", sp.sizeCmd, size), offset: offset, header: sp.header, isValue: sp.isValue, rows: rows}
	if cursor != "0" {
		at, held := cursor, offset+len(rows)
		w.next = func(ctx context.Context, exec executor.Executor, key string) (rowWindow, error) {
			return sp.window(ctx, exec, key, at, held, size)
		}
	}
	return w, nil
}

// parseScanReply splits a *SCAN reply into its cursor and its flat items.
func parseScanReply(cmd string, v any) (cursor string, items []any, err error) {
	top, ok := v.([]any)
	if !ok || len(top) != 2 {
		return "", nil, fmt.Errorf("unexpected %s reply %v", cmd, v)
	}
	items, ok = top[1].([]any)
	if !ok {
		return "", nil, fmt.Errorf("unexpected %s elements %v", cmd, top[1])
	}
	return string(bytesOf(top[0])), items, nil
}
