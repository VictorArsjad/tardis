package app

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
)

const (
	borderCells = 2 // cells the frame's border takes, across and down
	barRows     = 2 // the hint bar and the command bar under the frame
	// minimalBelow is the terminal height below which tardis is minimal
	// unless an explicit choice says otherwise (MIN-7).
	minimalBelow = 24

	minKeysPane = 46 // narrowest keys pane in the split view
	// splitWidth is the terminal width from which the keys list and the value
	// pane sit side by side (AC-19); narrower, one pane shows at a time.
	splitWidth = 100
	// flashReserve is how many cells of the right pane's border title the
	// flash keeps when the value title is long, so the flash never vanishes.
	flashReserve = 12
)

type paneMode int

const (
	modeSingle paneMode = iota // one pane at a time
	modeSplit                  // keys list and value pane side by side
)

type focus int

const (
	focusKeys focus = iota
	focusValue
)

// layoutChoice is the explicit layout-mode choice: from --minimal at start
// or a z press in the session. Unset means the terminal height decides
// (MIN-7). It is the one place the choice is kept; minimal() is the one
// place it is read for drawing.
type layoutChoice int

const (
	choiceUnset layoutChoice = iota
	choiceMinimal
	choiceFull
)

// minimal reports the effective layout mode (MIN-7): an explicit choice
// wins; otherwise fewer than minimalBelow rows is minimal. Resizing across
// the threshold flips only the automatic side.
func (m Model) minimal() bool {
	switch m.modeChoice {
	case choiceMinimal:
		return true
	case choiceFull:
		return false
	default:
		return m.h < minimalBelow
	}
}

// screenLayout is every layout decision for one render or resize, computed
// once (newLayout) and passed to whatever draws: no drawing code asks the
// width or the navigation stack again.
type screenLayout struct {
	mode    paneMode
	focus   focus // the pane the keys act on; in single mode, the pane showing
	minimal bool  // minimal (zen) mode (MIN-1..9); bordered is its negation
	// keysW and valueW are the cells inside each pane. In single mode both are
	// the full width, and only the focused pane draws.
	keysW, valueW int
	bodyH         int // lines inside the frame (in minimal mode with a value
	// open, the body's first line is the pane title — see frame — so bodyH
	// already excludes it and the pane plans for the rows actually shown)
	// bordered is derived: bordered = !minimal.
}

// newLayout lays out a w-wide screen whose frame (borders included) is frameH
// lines high. deep is whether the value pane is open. Minimal mode is always
// single-pane (Enter opens, Esc back), even at split width: a short
// terminal's rows go to the data, and mockup (i) is single-pane.
func newLayout(w, frameH int, deep, minimal bool) screenLayout {
	bordered := !minimal
	chrome := 0
	if bordered {
		chrome = borderCells
	}
	bodyH := frameH - chrome
	if minimal && deep {
		bodyH-- // the value pane's title row (frame draws it as body line one)
	}
	l := screenLayout{minimal: minimal, bodyH: max(1, bodyH)}
	if deep {
		l.focus = focusValue
	}
	if minimal || w < splitWidth {
		l.keysW = max(1, w-chrome)
		l.valueW = l.keysW
		return l
	}
	inner := w - chrome - 1 // one cell for the divider
	l.mode = modeSplit
	l.keysW = max(minKeysPane, inner*2/5)
	l.valueW = inner - l.keysW
	return l
}

// bottomRows is how many lines the bars under the frame take now. Full
// mode always has two (hint/prompt and command bar, CMD-1). Minimal mode
// has none by default: an open prompt takes the bottom line, and the
// command bar takes one only while MIN-3 shows it.
func (m Model) bottomRows(minimal bool) int {
	if !minimal {
		return barRows
	}
	n := 0
	if m.promptActive() {
		n++
	}
	if m.hdr.flash.FrontBar() {
		n++
	}
	return n
}

// frameHeight is the frame's height, borders included, on the screen under the
// header hdr and above the bars. It never drops below one body line.
// minimal is the caller's computed layout mode (S2).
func (m Model) frameHeight(hdr string, minimal bool) int {
	chrome := 0
	if !minimal {
		chrome = borderCells
	}
	return max(chrome+1, m.h-lineCount(hdr)-m.bottomRows(minimal))
}

// layout is the screen layout under the current header. The mode is
// computed once here (minimal()) and passed to every consumer below.
func (m Model) layout() screenLayout {
	minimal := m.minimal()
	return m.layoutUnder(m.headerView(minimal), minimal)
}

func (m Model) layoutUnder(hdr string, minimal bool) screenLayout {
	return newLayout(m.w, m.frameHeight(hdr, minimal), m.nav.deep(), minimal)
}

// topBorder is the frame's top line, the one owner of it. Each pane has its
// title (HELP-4): the keys pane KEYS and the database, the value pane its key.
// Narrow, only the pane showing has one. scanning… while a SCAN page is loading
// (KEYS-12) follows the keys title, and the current flash (HELP-5) comes last,
// so a title that does not fit loses the flash first. In the split view the
// flash is in the right pane and keeps flashReserve cells: the value title is
// cut instead.
func (m Model) topBorder(lay screenLayout) string {
	var scanning, flashed []string
	flashW := 0
	if f, ok := m.hdr.flash.Front(); ok {
		look := m.flashLook(f.Level)
		text := look.style.Render(look.icon + " " + m.opts.Theme.Text(f.Text))
		flashed, flashW = []string{text}, ansi.StringWidth(text)
	}
	if m.keys.Scanning() {
		scanning = []string{msg.Scanning}
	}
	keysTitles := append([]string{m.keysTitle()}, scanning...)
	switch {
	case lay.mode == modeSplit:
		title := m.valueTitle(lay)
		if flashW > 0 { // room for "─ title ─" and "─ flash ─" is 8 cells of chrome
			title = ansi.Truncate(title, max(1, lay.valueW-8-min(flashW, flashReserve)), "…")
		}
		return layout.SplitTopBorder(m.w, lay.keysW, m.sty.Border.Render, keysTitles, append([]string{title}, flashed...))
	case lay.focus == focusValue:
		// The value title is the long one (type, size, TTL, format): cut it so
		// the flash keeps its room, up to half the screen.
		title := m.valueTitle(lay)
		if flashW > 0 {
			title = ansi.Truncate(title, max(1, m.w-10-min(flashW, m.w/2)), "…")
		}
		return layout.TopBorder(m.w, m.sty.Border.Render, append(append([]string{title}, scanning...), flashed...)...)
	}
	return layout.TopBorder(m.w, m.sty.Border.Render, append(keysTitles, flashed...)...)
}

// frame is the screen lines of the frame for lay: top border, body, bottom border.
func (m Model) frame(lay screenLayout) string {
	bordered := !lay.minimal
	side, divider := "", m.sty.Border.Render("│")
	if bordered {
		side = divider
	}
	var rows []string
	list := func() []string {
		return layout.Block(strings.Split(m.keys.View(lay.focus == focusKeys), "\n"), lay.keysW, lay.bodyH)
	}
	switch {
	case lay.mode == modeSplit:
		left, right := list(), m.valueBody(lay)
		for i := range left {
			rows = append(rows, side+left[i]+divider+right[i]+side)
		}
	case lay.focus == focusValue:
		body := m.valueBody(lay)
		if lay.minimal {
			// No border to carry the pane title (HELP-4): it is the body's
			// first line, with the short TTL (MIN-5). newLayout already
			// subtracted this row from bodyH (minimal && deep), so the
			// pane planned for exactly the rows shown here and nothing
			// is cut.
			rows = append(rows, side+layout.Fit(m.valueTitle(lay), lay.valueW)+side)
		}
		for _, l := range body {
			rows = append(rows, side+l+side)
		}
	default:
		for _, l := range list() {
			rows = append(rows, side+l+side)
		}
	}
	if !bordered {
		return strings.Join(rows, "\n")
	}
	bottom := "╰" + strings.Repeat("─", max(0, m.w-borderCells)) + "╯"
	if lay.mode == modeSplit {
		bottom = "╰" + strings.Repeat("─", lay.keysW) + "┴" + strings.Repeat("─", lay.valueW) + "╯"
	}
	return strings.Join(append(append([]string{m.topBorder(lay)}, rows...), m.sty.Border.Render(bottom)), "\n")
}
