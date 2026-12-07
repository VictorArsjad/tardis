// Package textarea is a small multi-line text editor widget: the text is
// lines of runes, a cursor moves over them, and View draws the part in view,
// wrapping long lines. It knows nothing of Bubble Tea: the owner passes key
// names (tea.KeyPressMsg.String) and their text, and pasted text to Insert.
//
// It never changes what is typed: no trimming, no newline normalisation. A
// line break is "\n"; a "\r" is an ordinary character (drawn as a symbol, never
// raw). Text returns exactly the runes inserted, joined by "\n".
//
// An Area is a value; every method returns the new Area.
package textarea

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var cursorStyle = lipgloss.NewStyle().Reverse(true)

// Area is the editor state.
type Area struct {
	lines    [][]rune
	row, col int // the cursor: a line and a rune offset in it
	want     int // the cell column up/down try to keep; -1 when not set
	top      int // first wrapped row shown
	w, h     int // cells wide and rows high of View
}

// New is an editor holding text, with the cursor at its end, drawn in w x h cells.
func New(text string, w, h int) Area {
	var lines [][]rune
	for _, l := range strings.Split(text, "\n") {
		lines = append(lines, []rune(l))
	}
	a := Area{lines: lines, row: len(lines) - 1, w: max(2, w), h: max(1, h), want: -1}
	a.col = len(lines[a.row])
	return a.reveal()
}

// Resize sets the size View draws.
func (a Area) Resize(w, h int) Area {
	a.w, a.h = max(2, w), max(1, h)
	return a.reveal()
}

// Text is everything typed, byte for byte as UTF-8.
func (a Area) Text() string {
	parts := make([]string, len(a.lines))
	for i, l := range a.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

// Row is the cursor's line, from 0.
func (a Area) Row() int { return a.row }

// Insert puts s at the cursor, verbatim: line breaks in it start new lines.
func (a Area) Insert(s string) Area {
	if s == "" {
		return a
	}
	parts := strings.Split(s, "\n")
	line := a.lines[a.row]
	tail := slices.Clone(line[a.col:])
	first := append(slices.Clone(line[:a.col]), []rune(parts[0])...)
	mid := make([][]rune, 0, len(parts))
	mid = append(mid, first)
	for _, p := range parts[1:] {
		mid = append(mid, []rune(p))
	}
	a.row += len(parts) - 1
	a.col = len(mid[len(mid)-1])
	mid[len(mid)-1] = append(mid[len(mid)-1], tail...)
	a.lines = slices.Concat(a.lines[:a.row-len(parts)+1], mid, a.lines[a.row-len(parts)+2:])
	a.want = -1
	return a.reveal()
}

// Key handles one key press: name is tea.KeyPressMsg.String, text its Text.
func (a Area) Key(name, text string) Area {
	vertical := false
	switch name {
	case "enter":
		return a.Insert("\n")
	case "tab":
		return a.Insert("\t")
	case "backspace":
		a = a.backspace()
	case "delete":
		a = a.del()
	case "left":
		a = a.left()
	case "right":
		a = a.right()
	case "home", "ctrl+a":
		a.col = 0
	case "end", "ctrl+e":
		a.col = len(a.lines[a.row])
	case "ctrl+home":
		a.row, a.col = 0, 0
	case "ctrl+end":
		a.row = len(a.lines) - 1
		a.col = len(a.lines[a.row])
	case "up":
		a, vertical = a.vertical(-1), true
	case "down":
		a, vertical = a.vertical(1), true
	case "pgup":
		a, vertical = a.vertical(-max(1, a.h-1)), true
	case "pgdown":
		a, vertical = a.vertical(max(1, a.h-1)), true
	default:
		if text != "" {
			return a.Insert(text)
		}
		return a
	}
	if !vertical {
		a.want = -1
	}
	return a.reveal()
}

func (a Area) edited(lines [][]rune) Area {
	a.lines = lines
	a.want = -1
	return a
}

func (a Area) backspace() Area {
	switch {
	case a.col > 0:
		ls := slices.Clone(a.lines)
		ls[a.row] = slices.Delete(slices.Clone(ls[a.row]), a.col-1, a.col)
		a.col--
		return a.edited(ls)
	case a.row > 0:
		ls := slices.Clone(a.lines)
		prev := len(ls[a.row-1])
		ls[a.row-1] = append(slices.Clone(ls[a.row-1]), ls[a.row]...)
		ls = slices.Delete(ls, a.row, a.row+1)
		a.row--
		a.col = prev
		return a.edited(ls)
	}
	return a
}

func (a Area) del() Area {
	ls := slices.Clone(a.lines)
	switch {
	case a.col < len(ls[a.row]):
		ls[a.row] = slices.Delete(slices.Clone(ls[a.row]), a.col, a.col+1)
		return a.edited(ls)
	case a.row < len(ls)-1:
		ls[a.row] = append(slices.Clone(ls[a.row]), ls[a.row+1]...)
		ls = slices.Delete(ls, a.row+1, a.row+2)
		return a.edited(ls)
	}
	return a
}

func (a Area) left() Area {
	switch {
	case a.col > 0:
		a.col--
	case a.row > 0:
		a.row--
		a.col = len(a.lines[a.row])
	}
	return a
}

func (a Area) right() Area {
	switch {
	case a.col < len(a.lines[a.row]):
		a.col++
	case a.row < len(a.lines)-1:
		a.row++
		a.col = 0
	}
	return a
}

// seg is one wrapped row: runes [from, to) of line.
type seg struct{ line, from, to int }

// shown is how a rune is drawn: control characters as their symbol, so a raw
// tab or CR never reaches the terminal. Every shown rune is one cell or the
// width of the rune itself.
func shown(r rune) string {
	switch {
	case r < 0x20:
		return string(rune(0x2400 + r))
	case r == 0x7f:
		return "␡"
	}
	return string(r)
}

func width(r rune) int { return ansi.StringWidth(shown(r)) }

// segs is every wrapped row. A row holds at most w-1 cells, so the cursor
// always has a cell after the text.
func (a Area) segs() []seg {
	limit := a.w - 1
	var out []seg
	for i, l := range a.lines {
		from, cells := 0, 0
		for j, r := range l {
			rw := width(r)
			if cells+rw > limit && j > from {
				out = append(out, seg{i, from, j})
				from, cells = j, 0
			}
			cells += rw
		}
		out = append(out, seg{i, from, len(l)})
	}
	return out
}

// at finds the wrapped row that holds the cursor and its cell column in it.
func (a Area) at(ss []seg) (idx, x int) {
	for i, s := range ss {
		if s.line != a.row {
			continue
		}
		last := i+1 == len(ss) || ss[i+1].line != a.row
		if a.col >= s.from && (a.col < s.to || last) {
			for _, r := range a.lines[a.row][s.from:a.col] {
				x += width(r)
			}
			return i, x
		}
	}
	return 0, 0
}

func (a Area) vertical(n int) Area {
	ss := a.segs()
	idx, x := a.at(ss)
	if a.want < 0 {
		a.want = x
	}
	to := max(0, min(len(ss)-1, idx+n))
	s := ss[to]
	cells, col := 0, s.from
	for col < s.to && cells+width(a.lines[s.line][col]) <= a.want {
		cells += width(a.lines[s.line][col])
		col++
	}
	a.row, a.col = s.line, col
	return a
}

// reveal scrolls the least that shows the cursor.
func (a Area) reveal() Area {
	ss := a.segs()
	idx, _ := a.at(ss)
	switch {
	case idx < a.top:
		a.top = idx
	case idx >= a.top+a.h:
		a.top = idx - a.h + 1
	}
	a.top = max(0, min(a.top, max(0, len(ss)-1)))
	return a
}

// View is exactly h rows of w cells: the text in view with the cursor drawn
// as a reversed cell.
func (a Area) View() []string {
	ss := a.segs()
	idx, _ := a.at(ss)
	out := make([]string, 0, a.h)
	for i := a.top; i < min(len(ss), a.top+a.h); i++ {
		s := ss[i]
		var b strings.Builder
		cells := 0
		for j := s.from; j < s.to; j++ {
			r := a.lines[s.line][j]
			cells += width(r)
			if i == idx && j == a.col {
				b.WriteString(cursorStyle.Render(shown(r)))
			} else {
				b.WriteString(shown(r))
			}
		}
		if i == idx && a.col >= s.to {
			b.WriteString(cursorStyle.Render(" "))
			cells++
		}
		out = append(out, b.String()+strings.Repeat(" ", max(0, a.w-cells)))
	}
	for len(out) < a.h {
		out = append(out, strings.Repeat(" ", a.w))
	}
	return out
}
