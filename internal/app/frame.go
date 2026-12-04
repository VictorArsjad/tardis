package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
)

const (
	borderCells = 2 // cells the frame's border takes, across and down
	barRows     = 2 // the hint bar and the command bar under the frame

	minKeysPane = 46 // narrowest keys pane in the split view
	// splitWidth is the terminal width from which the keys list and the value
	// pane sit side by side (AC-19); narrower, one pane shows at a time.
	splitWidth = 100
	// flashReserve is how many cells of the right pane's border title the
	// flash keeps when the value title is long, so the flash never vanishes.
	flashReserve = 12
)

var borderFG = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))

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

// screenLayout is every layout decision for one render or resize, computed
// once (newLayout) and passed to whatever draws: no drawing code asks the
// width or the navigation stack again.
type screenLayout struct {
	mode  paneMode
	focus focus // the pane the keys act on; in single mode, the pane showing
	// keysW and valueW are the cells inside each pane. In single mode both are
	// the full width, and only the focused pane draws.
	keysW, valueW int
	bodyH         int  // lines inside the frame
	bordered      bool // the frame has its border; minimal mode (ticket 24) turns it off
}

// newLayout lays out a w-wide screen whose frame (borders included) is frameH
// lines high. deep is whether the value pane is open.
func newLayout(w, frameH int, deep, bordered bool) screenLayout {
	chrome := 0
	if bordered {
		chrome = borderCells
	}
	l := screenLayout{bordered: bordered, bodyH: max(1, frameH-chrome)}
	if deep {
		l.focus = focusValue
	}
	if w < splitWidth {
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

// frameHeight is the frame's height, borders included, on the screen under the
// header hdr and above the bars. It never drops below one body line.
func (m Model) frameHeight(hdr string) int {
	return max(borderCells+1, m.h-lineCount(hdr)-barRows)
}

// layout is the screen layout under the current header.
func (m Model) layout() screenLayout { return m.layoutUnder(m.headerView()) }

func (m Model) layoutUnder(hdr string) screenLayout {
	return newLayout(m.w, m.frameHeight(hdr), m.nav.deep(), true)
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
		look := flashLooks[f.Level]
		text := look.style.Render(look.icon + " " + f.Text)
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
		return layout.SplitTopBorder(m.w, lay.keysW, borderFG.Render, keysTitles, append([]string{title}, flashed...))
	case lay.focus == focusValue:
		// The value title is the long one (type, size, TTL, format): cut it so
		// the flash keeps its room, up to half the screen.
		title := m.valueTitle(lay)
		if flashW > 0 {
			title = ansi.Truncate(title, max(1, m.w-10-min(flashW, m.w/2)), "…")
		}
		return layout.TopBorder(m.w, borderFG.Render, append(append([]string{title}, scanning...), flashed...)...)
	}
	return layout.TopBorder(m.w, borderFG.Render, append(keysTitles, flashed...)...)
}

// frame is the screen lines of the frame for lay: top border, body, bottom border.
func (m Model) frame(lay screenLayout) string {
	side, divider := "", borderFG.Render("│")
	if lay.bordered {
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
		for _, l := range m.valueBody(lay) {
			rows = append(rows, side+l+side)
		}
	default:
		for _, l := range list() {
			rows = append(rows, side+l+side)
		}
	}
	if !lay.bordered {
		return strings.Join(rows, "\n")
	}
	bottom := "╰" + strings.Repeat("─", max(0, m.w-borderCells)) + "╯"
	if lay.mode == modeSplit {
		bottom = "╰" + strings.Repeat("─", lay.keysW) + "┴" + strings.Repeat("─", lay.valueW) + "╯"
	}
	return strings.Join(append(append([]string{m.topBorder(lay)}, rows...), borderFG.Render(bottom)), "\n")
}
