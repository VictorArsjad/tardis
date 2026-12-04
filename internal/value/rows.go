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
// and values, a set's members (ticket 12's lists and sorted sets reuse it).
// The pane draws the cells in columns and moves a selected row over them; it
// never wraps them, so a cell is one line.
type Table interface {
	Window
	// Header is the column titles.
	Header() []string
	// Cells is every row's cells as screen text: one line each, escaped,
	// and cut to a bounded length. In auto mode (manual false) each value is
	// shown in the format it detects (VIEW-10); once the user picked f, in f.
	// note is set when f is JSON and not one value could be shown as JSON.
	Cells(f Format, manual bool) (rows [][]string, note Note)
}

const (
	// maxCellBytes is how much of one element a window keeps. HSCAN has no
	// partial read of a value, so a huge one still arrives whole (a known
	// limit, ticket 21/23), but it is cut to this when the window is built:
	// what is held and rendered stays bounded. A JSON value is told as JSON
	// only when it fits.
	maxCellBytes = 4 << 10
	// maxCellText is the longest cell text, in bytes, before its ellipsis.
	maxCellText = 1 << 10
	// hexCellBytes is how many bytes a hex cell shows.
	hexCellBytes = 32
	// lineBreak stands for a line break inside a cell: a row is one line.
	lineBreak = "↵"
	ellipsis  = "…"
)

// cell is one element as a window keeps it: at most maxCellBytes of it.
type cell struct {
	b     []byte
	trunc bool // there was more than b
}

func newCell(v any) cell {
	b := bytesOf(v)
	if len(b) > maxCellBytes {
		return cell{b: bytes.Clone(b[:maxCellBytes]), trunc: true} // a copy, so the reply can be freed
	}
	return cell{b: b}
}

// detect is the format the cell opens in. A cut value is a window of a larger
// one: it is never JSON, and a rune cut at its end is not binary.
func (c cell) detect() Format {
	if c.trunc {
		return DetectWindow(c.b)
	}
	return Detect(c.b)
}

// show is the cell as one line of text, and the format it is in.
func (c cell) show(f Format, manual bool) (string, Format) {
	if !manual {
		f = c.detect()
	}
	switch f {
	case Hex:
		return hexInline(c.b, c.trunc), Hex
	case JSON:
		var out bytes.Buffer
		if !c.trunc && json.Valid(c.b) && json.Compact(&out, c.b) == nil {
			return clip(layout.EscapeName(out.String())), JSON
		}
	}
	return textInline(c.b, c.trunc), Text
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
	label   string   // the size part of the title: "HLEN 5000000"
	offset  int      // rows before this window
	header  []string // column titles
	isValue []bool   // per column: formats apply (false: shown as text)
	rows    [][]cell
	// next reads the window after this one; nil when this is the last.
	next func(ctx context.Context, exec executor.Executor, key string) (rowWindow, error)
}

func (w rowWindow) paged() bool { return w.offset > 0 || w.next != nil }

func (w rowWindow) Title() string {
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
				out[r][i] = textInline(c.b, c.trunc)
				continue
			}
			text, shown := c.show(f, manual)
			out[r][i] = text
			asJSON = asJSON || (shown == JSON && isJSONContainer(c.b)) // a bare 42 is valid JSON but no reason to say so
		}
	}
	if manual && f == JSON && !asJSON && len(w.rows) > 0 {
		return out, NoteNotJSON
	}
	return out, NoteNone
}

// Lines is the rows with their cells two spaces apart, for a caller that
// wants lines rather than columns. The pane uses Cells.
func (w rowWindow) Lines(f Format) ([]string, Note) {
	cells, note := w.Cells(f, true)
	lines := make([]string, len(cells))
	for i, row := range cells {
		lines[i] = strings.Join(row, "  ")
	}
	return lines, note
}

// Next replaces this window with the one after it. At the end it returns
// ErrEnd with this window as it now knows it: the last.
func (w rowWindow) Next(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	if w.next == nil {
		return w, ErrEnd
	}
	n, err := w.next(ctx, exec, key)
	if err != nil {
		if errors.Is(err, ErrEnd) { // the value shrank: nothing follows
			w.next = nil
			return w, ErrEnd
		}
		return w, err
	}
	return n, nil
}
