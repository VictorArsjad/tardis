package value

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// Order is the direction a stream is read in (VIEW-8).
type Order int

const (
	Oldest Order = iota // XRANGE, from the first entry: the default
	Newest              // XREVRANGE, from the last entry
)

// Other is the opposite order.
func (o Order) Other() Order {
	if o == Oldest {
		return Newest
	}
	return Oldest
}

const (
	// streamCount is the COUNT of a stream window. It is smaller than a list's:
	// an entry holds several fields, so the same count is far more bytes.
	streamCount = 100
	// streamLowCount is the COUNT once entries are large (see isBig).
	streamLowCount = 10
)

// A stream is read by ID, never by position: XRANGE key - + COUNT n, and for
// the window after it XRANGE key <ID after the last one shown> + COUNT n (or,
// newest first, XREVRANGE key + - COUNT n then XREVRANGE key <ID before the last
// one shown> - COUNT n). The exclusive form "(id" is Redis 6.2+; computing the
// next ID ourselves works on every version. The size in the title (XLEN) is as
// of the open. Entries added while the user pages are seen when a window
// reaches them (at the end of an oldest-first walk, after the full windows
// before it); one added behind what was already shown is seen only when o or
// reopening reads from the start again. Deleted entries are simply not there. A stream with no
// entries can exist (XDEL of all of them), and opens as an empty window.
//
// Streams are view-only (VIEW-8): a stream window offers no element to act on
// but the ID, and no edit is built on it.

// IDAfter is the smallest stream ID greater than id, so a read from it starts
// right after id. ok is false when id is not an ID or is the greatest one.
func IDAfter(id string) (string, bool) {
	ms, seq, ok := parseID(id)
	switch {
	case !ok:
		return "", false
	case seq < math.MaxUint64:
		seq++
	case ms < math.MaxUint64:
		ms, seq = ms+1, 0
	default:
		return "", false
	}
	return formatID(ms, seq), true
}

// IDBefore is the greatest stream ID smaller than id. ok is false when id is
// not an ID or is 0-0.
func IDBefore(id string) (string, bool) {
	ms, seq, ok := parseID(id)
	switch {
	case !ok:
		return "", false
	case seq > 0:
		seq--
	case ms > 0:
		ms, seq = ms-1, math.MaxUint64
	default:
		return "", false
	}
	return formatID(ms, seq), true
}

func parseID(id string) (ms, seq uint64, ok bool) {
	a, b, found := strings.Cut(id, "-")
	if !found {
		return 0, 0, false
	}
	ms, err1 := strconv.ParseUint(a, 10, 64)
	seq, err2 := strconv.ParseUint(b, 10, 64)
	return ms, seq, err1 == nil && err2 == nil
}

func formatID(ms, seq uint64) string {
	return strconv.FormatUint(ms, 10) + "-" + strconv.FormatUint(seq, 10)
}

// streamEntry is one entry as a window keeps it: its ID (whole) and its fields,
// name and value alternating, each cut as any value cell is.
type streamEntry struct {
	id     []byte
	fields []cell
}

// streamWindow is the Window of a stream: one stretch of entries in one order,
// and how to read the one after it. It is a Table with the columns ID and
// FIELDS, immutable like every window.
type streamWindow struct {
	order   Order
	size    int64 // XLEN as of the open
	offset  int   // rows before this window
	entries []streamEntry
	next    func(ctx context.Context, exec executor.Executor, key string) (streamWindow, error)
}

var _ Ordered = streamWindow{}

func openStream(ctx context.Context, exec executor.Executor, key string, order Order) (Window, error) {
	size, err := sizeOf(ctx, exec, "XLEN", key)
	if err != nil {
		return nil, err
	}
	w, err := streamRead(ctx, exec, streamQuery{key: key, order: order, size: size, count: streamCount})
	switch {
	case errors.Is(err, ErrEnd):
		// Nothing in the first window. A stream can legitimately be empty, so
		// only a key that is not there is gone.
		gone, err := isGone(ctx, exec, key)
		switch {
		case err != nil:
			return nil, err
		case gone:
			return nil, ErrGone
		}
		return streamWindow{order: order, size: size}, nil
	case err != nil:
		return nil, err
	}
	return w, nil
}

// streamQuery is one window to read.
type streamQuery struct {
	key    string
	order  Order
	from   string // "": the first window of order; else the first ID to read (included)
	offset int    // rows the windows before it showed
	size   int64  // XLEN as of the open
	count  int
}

// streamRead reads q.count entries from q.from on, towards the newest for
// Oldest and towards the oldest for Newest. ErrEnd means there were none.
func streamRead(ctx context.Context, exec executor.Executor, q streamQuery) (streamWindow, error) {
	cmd, start, end := "XRANGE", "-", "+"
	if q.order == Newest {
		cmd, start, end = "XREVRANGE", "+", "-"
	}
	if q.from != "" {
		start = q.from
	}
	r := exec.Do(ctx, executor.Cmd{Args: []any{cmd, q.key, start, end, "COUNT", q.count}})
	if r.Err != nil {
		return streamWindow{}, r.Err
	}
	items, ok := r.Value.([]any)
	if !ok {
		return streamWindow{}, fmt.Errorf("unexpected %s reply %v", cmd, r.Value)
	}
	if len(items) == 0 {
		return streamWindow{}, ErrEnd
	}
	entries := make([]streamEntry, len(items))
	sizes := make([]int, len(items))
	for i, it := range items {
		e, n, err := parseStreamEntry(it)
		if err != nil {
			return streamWindow{}, err
		}
		entries[i], sizes[i] = e, n
	}
	kept, big := fit(sizes, streamCount)
	if big {
		q.count = streamLowCount
	}
	w := streamWindow{order: q.order, size: q.size, offset: q.offset, entries: slices.Clone(entries[:kept])}
	// More follows when the byte budget cut the window, or when it came back
	// full (what Redis returned decides, not XLEN, which may be stale), unless
	// the last ID kept is the end of the ID space.
	if kept < len(items) || len(items) >= q.count {
		last := string(entries[kept-1].id)
		after, ok := IDAfter(last)
		if q.order == Newest {
			after, ok = IDBefore(last)
		}
		if ok {
			q.from, q.offset = after, q.offset+kept
			w.next = func(ctx context.Context, exec executor.Executor, key string) (streamWindow, error) {
				q.key = key
				return streamRead(ctx, exec, q)
			}
		}
	}
	return w, nil
}

// parseStreamEntry splits [id, [field, value, ...]] and says how many bytes it holds.
func parseStreamEntry(v any) (streamEntry, int, error) {
	pair, ok := v.([]any)
	if !ok || len(pair) != 2 {
		return streamEntry{}, 0, fmt.Errorf("unexpected stream entry %v", v)
	}
	id := bytesOf(pair[0])
	fields, _ := pair[1].([]any) // nil for an entry with no fields
	if pair[1] != nil && fields == nil {
		return streamEntry{}, 0, fmt.Errorf("unexpected stream fields %v", pair[1])
	}
	e := streamEntry{id: id, fields: make([]cell, len(fields))}
	n := len(id)
	for i, f := range fields {
		n += valueLen(f)
		e.fields[i] = newCell(f)
	}
	return e, n, nil
}

func (w streamWindow) paged() bool { return w.offset > 0 || w.next != nil }

// Title is the size and the rows. The order is not in it on purpose: the value
// pane's title puts it before the TTL (see windowTitle), because a narrow pane
// cuts the end of a long title and the order must survive that.
func (w streamWindow) Title() string {
	label := fmt.Sprintf("XLEN %d", w.size)
	switch {
	case len(w.entries) == 0:
		return label
	case w.paged():
		return fmt.Sprintf("%s  rows %d–%d", label, w.offset+1, w.offset+len(w.entries))
	}
	return label
}

func (w streamWindow) Empty() bool  { return len(w.entries) == 0 }
func (w streamWindow) More() bool   { return w.next != nil }
func (w streamWindow) Order() Order { return w.order }

func (w streamWindow) Header() []string { return []string{"ID", "FIELDS"} }

func (w streamWindow) Caveat() Caveat { return Caveat{} }

// Detect is the one format every field value is in, or text when they differ.
func (w streamWindow) Detect() Format {
	var common Format
	seen := false
	for _, e := range w.entries {
		for i := 1; i < len(e.fields); i += 2 {
			switch f := e.fields[i].detect(); {
			case !seen:
				common, seen = f, true
			case f != common:
				return Text
			}
		}
	}
	return common
}

// Cells is each entry's ID and its fields as "name=value", two spaces apart,
// every value in its own detected format (or f once the user picked it).
func (w streamWindow) Cells(f Format, manual bool) ([][]string, Note) {
	out := make([][]string, len(w.entries))
	asJSON := false
	for r, e := range w.entries {
		var b strings.Builder
		for i := 0; i+1 < len(e.fields) && b.Len() <= maxCellText; i += 2 {
			if i > 0 {
				b.WriteString("  ")
			}
			nb, cut := e.fields[i].head()
			b.WriteString(textInline(nb, cut))
			b.WriteString("=")
			text, shown := e.fields[i+1].show(f, manual)
			b.WriteString(text)
			asJSON = asJSON || (shown == JSON && isJSONContainer(e.fields[i+1].b))
		}
		out[r] = []string{textInline(e.id, false), clip(b.String())}
	}
	if manual && f == JSON && !asJSON && len(w.entries) > 0 {
		return out, NoteNotJSON
	}
	return out, NoteNone
}

// Element is the entry's ID (column 0), whole. A stream is view-only: the
// FIELDS column is not an element and yields nothing.
func (w streamWindow) Element(row, col int) ([]byte, bool) {
	if col != 0 {
		return nil, false
	}
	return w.entries[row].id, true
}

// Index finds an entry by its ID (column 0); the FIELDS column is not an element.
func (w streamWindow) Index(col int, raw []byte) (int, bool) {
	if col != 0 {
		return 0, false
	}
	for i, e := range w.entries {
		if bytes.Equal(e.id, raw) {
			return i, true
		}
	}
	return 0, false
}

func (w streamWindow) Offset() int { return w.offset }

func (w streamWindow) Next(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	if w.next == nil {
		return w, ErrEnd
	}
	n, err := w.next(ctx, exec, key)
	if errors.Is(err, ErrEnd) { // nothing follows: the stream ended, or is gone
		w.next = nil
		return w, endOrGone(ctx, exec, key)
	}
	if err != nil {
		return w, err
	}
	return n, nil
}

func (w streamWindow) Reorder(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	return openStream(ctx, exec, key, w.order.Other())
}
