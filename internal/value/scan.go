package value

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"github.com/VictorArsjad/tardis/internal/executor"
)

const (
	// scanCount is the COUNT of a *SCAN reply and the number of elements a
	// window is about: it ends once it holds this many. A key of this size
	// or less is read to the cursor's end (VIEW-4, VIEW-6).
	scanCount = 1000
	// lowCount is the COUNT once elements are large: a reply's size is about
	// COUNT times the average element, so big elements ask for fewer.
	lowCount = 100
	// bigElement is the average element size, in bytes, from which the
	// following replies use lowCount (for the rest of the window and for the
	// windows after it).
	bigElement = 1 << 10
	// windowBytes is the byte budget of a window: it ends once the elements
	// of its replies add up to this, however few they are.
	windowBytes = 1 << 20
	// maxScanReplies bounds the replies one window follows: a sparse
	// structure may answer with few or no elements for a long while.
	maxScanReplies = 1000
)

// What these bounds do and do not promise: what a window holds is bounded by
// scanCount rows and windowBytes of element bytes, checked after each reply,
// and a cell renders at most maxCellText. One reply is as large as Redis
// makes it: COUNT is only a hint, small encodings (listpack, intset) answer
// the whole key at once with cursor 0, and a single huge element arrives
// whole. See Table for what a window is.

// isBig reports whether n elements of total bytes average more than
// bigElement: the replies that follow ask for lowCount elements.
func isBig(total, n int) bool { return n > 0 && total/n > bigElement }

// fit is how many of the elements, of the given sizes in bytes, a window
// keeps: at most maxRows, and within windowBytes (at least one, whatever its
// size), in order. big reports that they average more than bigElement.
func fit(sizes []int, maxRows int) (keep int, big bool) {
	total, kept := 0, 0
	for _, n := range sizes {
		total += n
	}
	for keep < len(sizes) && keep < maxRows && (keep == 0 || kept+sizes[keep] <= windowBytes) {
		kept += sizes[keep]
		keep++
	}
	return keep, isBig(total, len(sizes))
}

// scanSpec is what differs between the types read with a *SCAN command.
type scanSpec struct {
	sizeCmd  string // HLEN, SCARD
	scanCmd  string // HSCAN, SSCAN
	perElem  int    // reply items per element: 2 for field and value, 1 for a member
	identity int    // the column that names the element: kept whole
	header   []string
	isValue  []bool
}

var (
	hashSpec = scanSpec{"HLEN", "HSCAN", 2, 0, []string{"FIELD", "VALUE"}, []bool{false, true}}
	setSpec  = scanSpec{"SCARD", "SSCAN", 1, 0, []string{"MEMBER"}, []bool{true}}
)

// SizeUnknown is the size of a key whose size command the server refuses
// (CAP-6): the key opens with the same bounded reads, and its title says
// "size ?".
const SizeUnknown = -1

type noSizeKey struct{}

// WithoutSize returns a context under which the readers do not ask for a size
// at all: the server refused that command before (CAP-1), so asking again
// would only fail again.
func WithoutSize(ctx context.Context) context.Context {
	return context.WithValue(ctx, noSizeKey{}, true)
}

// sizeOf asks for the key's size. A reply that is not a number is an error:
// it is not the same as an empty key. When the server answers that it does not
// serve the command, or the caller said not to ask (WithoutSize), the size is
// SizeUnknown and the open goes on with its bounded reads (CAP-6).
func sizeOf(ctx context.Context, exec executor.Executor, cmd, key string) (int64, error) {
	if ctx.Value(noSizeKey{}) != nil {
		return SizeUnknown, nil
	}
	r := exec.Do(ctx, executor.Cmd{Args: []any{cmd, key}})
	if r.Record.Denied() {
		return SizeUnknown, nil
	}
	if r.Err != nil {
		return 0, r.Err
	}
	n, ok := r.Value.(int64)
	if !ok {
		return 0, fmt.Errorf("unexpected %s reply %v", cmd, r.Value)
	}
	return n, nil
}

// sizeLabel is the size part of a title: "HLEN 5", or "size ?" when unknown.
func sizeLabel(cmd string, size int64) string {
	if size == SizeUnknown {
		return "size ?"
	}
	return fmt.Sprintf("%s %d", cmd, size)
}

// open reads the size first, then the first window. The elements are never
// asked for in one go: a window is a few *SCAN replies of COUNT scanCount, and
// m reads the next one (ADR-0003).
func (sp scanSpec) open(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	size, err := sizeOf(ctx, exec, sp.sizeCmd, key)
	if err != nil {
		return nil, err
	}
	if size == 0 {
		return nil, ErrGone
	}
	w, err := sp.window(ctx, exec, key, "0", 0, size, scanCount)
	switch {
	case errors.Is(err, ErrEnd):
		return nil, ErrGone // the key was there for the size and gone for the scan
	case err != nil:
		return nil, err
	}
	return w, nil
}

// window reads from cursor until it holds scanCount elements, windowBytes of
// them, or the cursor comes back 0, or maxScanReplies replies went by.
// offset is how many rows the windows before it showed; count is the COUNT
// to start with. An element a *SCAN reply repeats (it may) is kept once in
// the window. Past maxScanReplies the rows read so far are the window (none:
// an empty one) and it pages on from where the read stopped. ErrEnd means
// the cursor ended and nothing was found.
//
// If the very first reply, of a read from cursor 0, holds the whole key with
// cursor 0 (a small encoding), only the first scanCount rows within the byte
// budget are kept: there is no cursor to read the others with, and the
// window says so (CaveatWholeKey).
func (sp scanSpec) window(ctx context.Context, exec executor.Executor, key, cursor string, offset int, size int64, count int) (rowWindow, error) {
	start := cursor
	var rows [][]cell
	var sizes []int // each row's bytes in the reply
	seen := map[string]struct{}{}
	held, replies := 0, 0
	for ; replies < maxScanReplies; replies++ {
		r := exec.Do(ctx, executor.Cmd{Args: []any{sp.scanCmd, key, cursor, "COUNT", count}})
		if r.Err != nil {
			return rowWindow{}, r.Err
		}
		next, items, err := parseScanReply(sp.scanCmd, r.Value)
		if err != nil {
			return rowWindow{}, err
		}
		replyBytes, elems := 0, 0
		for i := 0; i+sp.perElem <= len(items); i += sp.perElem {
			elems++
			row, n := sp.row(items[i : i+sp.perElem])
			replyBytes += n
			// The dedupe keys are views of the identity bytes the row holds:
			// no second copy of a long name.
			id := unsafe.String(unsafe.SliceData(row[sp.identity].b), len(row[sp.identity].b))
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			rows, sizes = append(rows, row), append(sizes, n)
		}
		held += replyBytes
		if isBig(replyBytes, elems) {
			count = lowCount
		}
		cursor = next
		if cursor == "0" || len(rows) >= scanCount || held >= windowBytes {
			replies++
			break
		}
	}
	w := rowWindow{label: sizeLabel(sp.sizeCmd, size), offset: offset, header: sp.header, isValue: sp.isValue}
	if cursor == "0" && len(rows) == 0 {
		return rowWindow{}, ErrEnd
	}
	if len(rows) == 0 { // sparse: nothing in this stretch, but there is more
		w.caveat = Caveat{Kind: CaveatNoRows}
	}
	if cursor == "0" && start == "0" && replies == 1 && (len(rows) > scanCount || held > windowBytes) {
		keep, _ := fit(sizes, scanCount)
		w.caveat = Caveat{Kind: CaveatWholeKey, Shown: keep, Total: len(rows)}
		rows = rows[:keep:keep] // the rest can be freed
	}
	w.rows = rows
	if cursor != "0" {
		at, shown, low := cursor, offset+len(rows), count
		w.next = func(ctx context.Context, exec executor.Executor, key string) (rowWindow, error) {
			return sp.window(ctx, exec, key, at, shown, size, low)
		}
	}
	return w, nil
}

// row is one element's cells from its reply items, and the bytes of the
// element in the reply. The identity cell is whole; the others are cut.
func (sp scanSpec) row(items []any) ([]cell, int) {
	row := make([]cell, len(items))
	n := 0
	for j, it := range items {
		if j == sp.identity {
			b := bytesOf(it)
			row[j] = cell{b: b, complete: true}
			n += len(b)
			continue
		}
		n += valueLen(it)
		row[j] = newCell(it)
	}
	return row, n
}

// isGone asks whether the key no longer exists (EXISTS): it was deleted or
// expired while the user paged (VIEW-12).
func isGone(ctx context.Context, exec executor.Executor, key string) (gone bool, err error) {
	r := exec.Do(ctx, executor.Cmd{Args: []any{"EXISTS", key}})
	if r.Err != nil {
		return false, r.Err
	}
	n, _ := r.Value.(int64)
	return n == 0, nil
}

// endOrGone is what a read past the end that found nothing means: ErrGone if
// the key is gone, ErrEnd if it is still there and just has nothing more, or
// the error of the EXISTS.
func endOrGone(ctx context.Context, exec executor.Executor, key string) error {
	gone, err := isGone(ctx, exec, key)
	switch {
	case err != nil:
		return err
	case gone:
		return ErrGone
	}
	return ErrEnd
}

// valueLen is the length of a reply item.
func valueLen(v any) int {
	switch x := v.(type) {
	case string:
		return len(x)
	case []byte:
		return len(x)
	}
	return 0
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
