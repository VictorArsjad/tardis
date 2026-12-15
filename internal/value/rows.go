package value

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// Table is a Window of elements shown as rows with columns: a hash's fields
// and values, a set's members, a list's indexes and items, a sorted set's
// members and scores. (A stream's entries are a Table of their own kind: see
// streamWindow.) The pane draws the cells in columns and moves a
// selected row over them; it never wraps them, so a cell is one line.
//
// What a window is, honestly:
//   - It holds one stretch of the key, never the whole of it. What tardis
//     holds and renders is bounded (rows, bytes, cell text). What one reply
//     brings is not: Redis ignores COUNT for small encodings (listpack,
//     intset) and sends the whole key, and a single huge element arrives
//     whole (a known limit, tickets 21/23).
//   - The size in the title (HLEN, SCARD, LLEN, ZCARD) is as of the open; m
//     does not read it again.
//   - A hash or set pages by *SCAN cursor, which guarantees an element is
//     returned at least once. Duplicates are dropped within a window only, so
//     an element can show in two windows. "rows a–b" counts the rows this
//     window shows, not positions in the key.
//   - A list or sorted set pages by position (LRANGE, ZRANGE over
//     [start, start+999]): "rows a–b" are positions, and a list's INDEX is the
//     real index. A window may end early at the byte budget; m continues
//     from the next element. Elements pushed or removed while paging can move
//     a row between windows (shown twice, or missed): the positions are as of
//     each read.
//
// Which column names an element, for acting on it: a hash's FIELD, a set's
// and a sorted set's MEMBER, and a list's INDEX (its Element is the decimal
// index; the ITEM is the value, which a list edit sends with the index).
//
// For a list's element ops (ticket 17): an edit or delete of an item must
// refuse an incomplete ITEM (Element's complete is false), and must read the
// item at the index again just before LSET or LREM and refuse if it is not the
// one the user saw: the list moves under the window (pushes and pops shift the
// indexes), and LSET/LREM act on what is at the index now.
type Table interface {
	Window
	// Header is the column titles.
	Header() []string
	// Cells is every row's cells as screen text: one line each, escaped,
	// and cut to a bounded length. In auto mode (manual false) each value is
	// shown in the format it detects (VIEW-10); once the user picked f, in f.
	// note is set when f is JSON and not one value could be shown as JSON.
	// Cells are for the eye: do not act on them.
	Cells(f Format, manual bool) (rows [][]string, note Note)
	// Element is the bytes of one cell as read, for acting on it (tickets
	// 15 and 16). The identity column (a hash field, a member, a list's
	// index) is always whole and complete is true. Any other column keeps at most a bounded
	// prefix of the value: complete is false when it was cut, and then
	// raw is only a prefix. An action must refuse an element that is not
	// complete and never send a prefix as if it were the value.
	Element(row, col int) (raw []byte, complete bool)
	// Index is the first row whose complete cell in col equals raw: to find
	// an element again after a re-read (ticket 16), or to see whether a
	// name is in the window (a hash field being added). It finds only what
	// this window holds; ok is false for a cell that was cut.
	Index(col int, raw []byte) (row int, ok bool)
	// Offset is how many rows lie before this window: 0 for the first page.
	Offset() int
	// Caveat is what the user should be told when the window arrives, or
	// CaveatNone.
	Caveat() Caveat
}

// CaveatKind is something about a window the user should be told.
type CaveatKind int

const (
	CaveatNone CaveatKind = iota
	// CaveatWholeKey: Redis answered the whole key in one reply with no
	// cursor to continue from, and only the first Shown of its Total
	// elements are held.
	CaveatWholeKey
	// CaveatNoRows: the read gave up after many replies without an element;
	// the window is empty but m reads on.
	CaveatNoRows
)

// Caveat is a CaveatKind with its numbers.
type Caveat struct {
	Kind         CaveatKind
	Shown, Total int
}

const (
	// maxCellBytes is how much of one value a window keeps, and how much of
	// any element it detects and shows a format of. A value is cut to this
	// when the window is built (Element says complete is false); the reply it
	// came in is as large as Redis sent it (see Table). An identity cell (a
	// field name, a member) is kept whole. A JSON value is told as JSON only
	// when it fits.
	maxCellBytes = 4 << 10
	// maxCellText is the longest cell text, in bytes, before its ellipsis.
	maxCellText = 1 << 10
	// hexCellBytes is how many bytes a hex cell shows.
	hexCellBytes = 32
	// lineBreak stands for a line break inside a cell: a row is one line.
	lineBreak = "↵"
	ellipsis  = "…"
)

// cell is one element as a window keeps it. An identity cell (a hash field,
// a member, a list index) holds all of it; any other holds at most maxCellBytes.
type cell struct {
	b        []byte
	complete bool // b is all of the element
}

// newCell keeps a value, cut to maxCellBytes.
func newCell(v any) cell {
	b := bytesOf(v)
	if len(b) > maxCellBytes {
		return cell{b: bytes.Clone(b[:maxCellBytes])} // a copy, so the reply can be freed
	}
	return cell{b: b, complete: true}
}

// head is what is shown and detected of the cell: at most maxCellBytes, and
// whether it is cut.
func (c cell) head() (b []byte, cut bool) {
	if len(c.b) > maxCellBytes {
		return c.b[:maxCellBytes], true
	}
	return c.b, !c.complete
}

// detect is the format the cell opens in. A cut value is a window of a larger
// one: it is never JSON, and a rune cut at its end is not binary.
func (c cell) detect() Format {
	b, cut := c.head()
	if cut {
		return DetectWindow(b)
	}
	return Detect(b)
}

// show is the cell as one line of text, and the format it is in.
func (c cell) show(f Format, manual bool) (string, Format) {
	if !manual {
		f = c.detect()
	}
	b, cut := c.head()
	switch f {
	case Hex:
		return hexInline(b, cut), Hex
	case JSON:
		var out bytes.Buffer
		if !cut && json.Valid(b) && json.Compact(&out, b) == nil {
			return clip(layout.EscapeName(out.String())), JSON
		}
	}
	return textInline(b, cut), Text
}

// textInline is b as one line: line breaks show as ↵, tabs as spaces.
func textInline(b []byte, more bool) string {
	if len(b) > maxCellText {
		cut := maxCellText
		for cut > 0 && !utf8.RuneStart(b[cut]) {
			cut--
		}
		b, more = b[:cut], true
	}
	s := strings.Join(textLines(b), lineBreak)
	return layout.EscapeName(s) + tail(more)
}

func tail(more bool) string {
	if more {
		return ellipsis
	}
	return ""
}

// clip cuts an already escaped line to maxCellText bytes.
func clip(s string) string {
	if len(s) <= maxCellText {
		return s
	}
	cut := maxCellText
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ellipsis
}

// hexInline is the first hexCellBytes of b as "00 01 fe".
func hexInline(b []byte, more bool) string {
	if len(b) > hexCellBytes {
		b, more = b[:hexCellBytes], true
	}
	out := make([]byte, 0, len(b)*3+3)
	for i, c := range b {
		if i > 0 {
			out = append(out, ' ')
		}
		out = append(out, hexDigits[c>>4], hexDigits[c&0xf])
	}
	return string(out) + tail(more)
}

// rowWindow is the Window of a Table: one window of rows, and how to read the
// one after it. A reader builds one per window, so it is immutable.
type rowWindow struct {
	label   string   // the size part of the title: "HLEN 5000000", as of the open
	offset  int      // rows before this window
	header  []string // column titles
	isValue []bool   // per column: formats apply (false: shown as text)
	right   []bool   // per column: padded on the left to line up (nil: none)
	rows    [][]cell
	caveat  Caveat
	// next reads the window after this one; nil when this is the last.
	next func(ctx context.Context, exec executor.Executor, key string) (rowWindow, error)
}

func (w rowWindow) paged() bool {
	return w.offset > 0 || w.next != nil || w.caveat.Kind == CaveatWholeKey
}

func (w rowWindow) Title() string {
	if len(w.rows) == 0 {
		return w.label + "  no rows here"
	}
	if w.paged() {
		return fmt.Sprintf("%s  rows %d–%d", w.label, w.offset+1, w.offset+len(w.rows))
	}
	return w.label
}

func (w rowWindow) Empty() bool { return len(w.rows) == 0 }

func (w rowWindow) More() bool { return w.next != nil }

func (w rowWindow) Header() []string { return w.header }

// Detect is the one format every value is in, or text when they differ: the
// title's fmt. Each cell still shows in its own (see Cells).
func (w rowWindow) Detect() Format {
	var common Format
	seen := false
	for _, row := range w.rows {
		for i, c := range row {
			if !w.isValue[i] {
				continue
			}
			switch f := c.detect(); {
			case !seen:
				common, seen = f, true
			case f != common:
				return Text
			}
		}
	}
	return common
}

func (w rowWindow) Cells(f Format, manual bool) ([][]string, Note) {
	out := make([][]string, len(w.rows))
	asJSON := false
	for r, row := range w.rows {
		out[r] = make([]string, len(row))
		for i, c := range row {
			if !w.isValue[i] {
				b, cut := c.head()
				out[r][i] = textInline(b, cut)
				continue
			}
			text, shown := c.show(f, manual)
			out[r][i] = text
			asJSON = asJSON || (shown == JSON && isJSONContainer(c.b)) // a bare 42 is valid JSON but no reason to say so
		}
	}
	w.alignRight(out)
	if manual && f == JSON && !asJSON && len(w.rows) > 0 {
		return out, NoteNotJSON
	}
	return out, NoteNone
}

// alignRight pads the cells of a right-aligned column with spaces on the left
// to the widest one (numbers: an index, a score). They stay one line each.
func (w rowWindow) alignRight(out [][]string) {
	for i, r := range w.right {
		if !r {
			continue
		}
		width := 0
		for _, row := range out {
			width = max(width, utf8.RuneCountInString(row[i]))
		}
		for _, row := range out {
			row[i] = strings.Repeat(" ", width-utf8.RuneCountInString(row[i])) + row[i]
		}
	}
}

// Next replaces this window with the one after it. At the end it returns
// ErrEnd with this window as it now knows it: the last.
func (w rowWindow) Next(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	if w.next == nil {
		return w, ErrEnd
	}
	n, err := w.next(ctx, exec, key)
	if err != nil {
		if errors.Is(err, ErrEnd) { // the value shrank, or is gone: nothing follows
			w.next = nil
			return w, endOrGone(ctx, exec, key)
		}
		return w, err
	}
	return n, nil
}

func (w rowWindow) Element(row, col int) ([]byte, bool) {
	c := w.rows[row][col]
	return c.b, c.complete
}

func (w rowWindow) Index(col int, raw []byte) (int, bool) {
	for i, r := range w.rows {
		if col < len(r) && r[col].complete && bytes.Equal(r[col].b, raw) {
			return i, true
		}
	}
	return 0, false
}

func (w rowWindow) Offset() int { return w.offset }

func (w rowWindow) Caveat() Caveat { return w.caveat }
