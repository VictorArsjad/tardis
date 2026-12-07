// Package overlay draws a bordered box over a screen that stays visible
// around it. The help modal uses it; the confirm dialogs and the `:` reply
// reuse it. It knows nothing about what the box says: the owner gives the
// lines, forwards the scroll keys and decides what closes it.
package overlay

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/layout"
)

// Rect is a block of screen cells.
type Rect struct{ X, Y, W, H int }

const (
	chrome     = 4 // border and one space of padding on each side
	margin     = 1 // cells of the view kept around a box that fits
	minVisible = 3 // fewest content rows worth a box; below it the box fills the screen
)

var faint = lipgloss.NewStyle().Faint(true)

// Box is the overlay. It is a value; Fit must be called before Render and
// again whenever the terminal is resized.
type Box struct {
	title, footer string
	head          string // pinned row above the scrolling lines
	hasHead       bool
	n             int              // how many content rows there are
	at            func(int) string // row i: from the lines, or the owner's function
	width         int              // widest row, when the rows are lines; virtual rows set none
	keep          int              // a row to keep in view at every Fit
	hasKeep       bool
	closeKeys     []string
	scroll        int
	screen        Rect // the screen the box was fitted to
	fitted        bool
	pos           Rect
	full          bool
}

// New is a box with a title in its top border, content lines, and a footer
// line (the key hints) at the bottom. closeKeys are the key names (as
// tea.KeyPressMsg.String reports them) that close it.
func New(title, footer string, lines []string, closeKeys ...string) Box {
	return Box{title: title, footer: footer, closeKeys: closeKeys}.WithLines(lines)
}

// WithLines replaces the content and keeps the scroll, clamped to the new
// length. Call Fit again afterwards, as the size may have changed.
func (b Box) WithLines(lines []string) Box {
	b.n, b.width = len(lines), lineWidth(lines)
	b.at = func(i int) string { return lines[i] }
	return b.Scroll(0)
}

// WithRows replaces the content with n virtual rows: at(i) is called only for
// the rows on show, each time the box is drawn. The box is as wide as its
// head, title and footer need (rows are cut to it), so give the head the
// width the rows should have. Call Fit again afterwards.
func (b Box) WithRows(n int, at func(int) string) Box {
	b.n, b.at, b.width = n, at, 0
	return b.Scroll(0)
}

// Keep asks for row i to be in view whenever the box is fitted: with the
// scroll it had (ScrollLike), the least scrolling that shows it.
func (b Box) Keep(i int) Box {
	b.keep, b.hasKeep = i, true
	return b
}

// ScrollLike takes the scroll position of old, so a rebuilt box does not jump.
func (b Box) ScrollLike(old Box) Box {
	b.scroll = old.scroll
	return b.Scroll(0)
}

// WithHead pins a row (column titles) above the content: it does not scroll.
// Call Fit again afterwards.
func (b Box) WithHead(head string) Box {
	b.head, b.hasHead = head, true
	return b
}

// Retitle changes the title and the footer and keeps everything else, the
// scroll included.
func (b Box) Retitle(title, footer string) Box {
	b.title, b.footer = title, footer
	return b
}

// Reveal scrolls the least that brings line i into view.
func (b Box) Reveal(i int) Box {
	switch {
	case i < b.scroll:
		b.scroll = i
	case i >= b.scroll+b.visible():
		b.scroll = i - b.visible() + 1
	}
	return b.Scroll(0)
}

// headRows is how many rows the pinned head takes.
func (b Box) headRows() int {
	if b.hasHead {
		return 1
	}
	return 0
}

// Closes reports whether key closes the box.
func (b Box) Closes(key string) bool { return slices.Contains(b.closeKeys, key) }

// Full reports whether the box fills the whole screen because it did not fit.
func (b Box) Full() bool { return b.full }

// Fit places the box centred in area, a part of the screen. If the box does
// not fit there with a margin (or would show only a few rows), it fills the
// whole screen instead. A box taller than the room shrinks and scrolls.
func (b Box) Fit(screen, area Rect) Box {
	b.screen, b.fitted = screen, true
	wantW := chrome + max(b.width, ansi.StringWidth(b.head), ansi.StringWidth(b.footer), ansi.StringWidth(b.title)+2)
	wantH := b.n + 3 + b.headRows() // top border, head, footer, bottom border
	h := min(wantH, area.H-2*margin)
	if wantW+2*margin > area.W || h-3-b.headRows() < min(b.n, minVisible) {
		b.full = true
		b.pos = Rect{0, 0, screen.W, screen.H}
	} else {
		b.full = false
		b.pos = Rect{area.X + (area.W-wantW)/2, area.Y + (area.H-h)/2, wantW, h}
	}
	b = b.Scroll(0)
	if b.hasKeep {
		b = b.Reveal(b.keep)
	}
	return b
}

func (b Box) visible() int { return max(1, b.pos.H-3-b.headRows()) }

// Scroll moves the content by n lines (negative: up), staying inside it.
func (b Box) Scroll(n int) Box {
	b.scroll = max(0, min(b.scroll+n, b.n-b.visible()))
	return b
}

// ScrollTo puts content row i at the top, as far as the content allows: the
// last rows stay at the bottom of the box rather than leaving it half empty.
func (b Box) ScrollTo(i int) Box {
	b.scroll = i
	return b.Scroll(0)
}

// Page moves the content by dir (-1 or 1) boxes of rows.
func (b Box) Page(dir int) Box { return b.Scroll(dir * b.visible()) }

func lineWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l))
	}
	return w
}

// box is the box as screen lines, each pos.W cells wide.
func (b Box) box() []string {
	w := b.pos.W
	inner := max(0, w-chrome)
	top := "┌─ " + ansi.Truncate(b.title, max(0, w-6), "…") + " "
	top += strings.Repeat("─", max(0, w-1-ansi.StringWidth(top))) + "┐"
	row := func(s string) string { return "│ " + layout.Fit(s, inner) + " │" }
	out := []string{ansi.Truncate(top, w, "")}
	if b.hasHead {
		out = append(out, row(b.head))
	}
	for i := 0; i < b.visible(); i++ {
		s := ""
		if j := b.scroll + i; j < b.n {
			s = b.at(j)
		}
		out = append(out, row(s))
	}
	out = append(out, row(b.footer), "└"+strings.Repeat("─", max(0, w-2))+"┘")
	return out[:min(len(out), b.pos.H)]
}

// Render draws the box over bg, a screen of exactly screen.H lines. With dim
// the view around it is shown without colour and faint; without, it is left as
// it is (NO_COLOR).
func (b Box) Render(bg string, dim bool) string {
	lines := strings.Split(bg, "\n")
	if !b.fitted { // not placed by the owner: centre on the screen bg is
		whole := Rect{W: lineWidth(lines), H: len(lines)}
		b = b.Fit(whole, whole)
	}
	for len(lines) < b.screen.H {
		lines = append(lines, "")
	}
	w := b.screen.W
	shade := func(s string) string {
		if !dim || s == "" {
			return s
		}
		return faint.Render(ansi.Strip(s))
	}
	pad := func(s string) string {
		if n := w - ansi.StringWidth(s); n > 0 {
			s += strings.Repeat(" ", n)
		}
		return s
	}
	box := b.box()
	for y := range lines {
		l := pad(lines[y])
		i := y - b.pos.Y
		if i < 0 || i >= len(box) {
			lines[y] = shade(l)
			continue
		}
		lines[y] = shade(ansi.Cut(l, 0, b.pos.X)) + box[i] + shade(ansi.Cut(l, b.pos.X+b.pos.W, w))
	}
	return strings.Join(lines, "\n")
}
