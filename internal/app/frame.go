package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/layout"
)

const (
	borderCells = 2  // cells the frame's border takes, across and down
	minKeysPane = 46 // narrowest keys pane in the split view
	barRows     = 2  // the hint bar and the command bar under the frame
)

var (
	borderFG = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
)

// frameHeight is the frame's height, borders included, on the screen under the
// header hdr and above the bars. It never drops below one body line.
func (m Model) frameHeight(hdr string) int {
	return max(borderCells+1, m.h-lineCount(hdr)-barRows)
}

// split reports whether the keys list and the value pane show side by side.
func (m Model) split() bool { return m.w >= splitWidth }

// paneWidths are the room inside the frame for the keys list and, in the split
// view, the value pane. A divider takes one more cell between them.
func (m Model) paneWidths() (keysW, valueW int) {
	if !m.split() {
		return max(1, m.w-borderCells), 0
	}
	inner := m.w - borderCells - 1
	keysW = max(minKeysPane, inner*2/5)
	return keysW, inner - keysW
}

// bodySize is the room inside the frame, what the keys list draws in.
func (m Model) bodySize() (w, h int) {
	w, _ = m.paneWidths()
	return w, m.frameHeight(m.headerView()) - borderCells
}

// topBorder is the frame's top line, the one owner of it. Each pane has its
// title (HELP-4): the keys pane KEYS and the database, the value pane its key.
// Narrow, only the pane showing has one. scanning… while a SCAN page is loading
// (KEYS-12) follows the keys title, and the current flash (HELP-5) comes last,
// so a title that does not fit loses the flash first.
func (m Model) topBorder() string {
	var scanning, flashed []string
	if m.keys.Scanning() {
		scanning = []string{"scanning…"}
	}
	if f, ok := m.hdr.flash.Front(); ok {
		look := flashLooks[f.Level]
		flashed = []string{look.style.Render(look.icon + " " + f.Text)}
	}
	keysTitles := append([]string{m.keysTitle()}, scanning...)
	if m.split() {
		kw, _ := m.paneWidths()
		return layout.SplitTopBorder(m.w, kw, borderFG.Render, keysTitles, append([]string{m.valueTitle()}, flashed...))
	}
	if m.nav.deep() {
		return layout.TopBorder(m.w, borderFG.Render, append(append([]string{m.valueTitle()}, scanning...), flashed...)...)
	}
	return layout.TopBorder(m.w, borderFG.Render, append(keysTitles, flashed...)...)
}

// fit cuts s to w cells or pads it with spaces.
func fit(s string, w int) string {
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// frame is the bordered body, height screen lines including both borders.
func (m Model) frame(height int) string {
	h := height - borderCells
	side := borderFG.Render("│")
	kw, vw := m.paneWidths()
	list := m.keys.Dimmed(m.split() && m.nav.deep()).View()
	var rows []string
	switch {
	case m.split():
		left, right := strings.Split(list, "\n"), m.valueBody(vw, h)
		for i := range left {
			rows = append(rows, side+left[i]+side+right[i]+side)
		}
	case m.nav.deep():
		for _, l := range m.valueBody(kw, h) {
			rows = append(rows, side+l+side)
		}
	default:
		for _, l := range strings.Split(list, "\n") {
			rows = append(rows, side+l+side)
		}
	}
	bottom := "╰" + strings.Repeat("─", max(0, m.w-borderCells)) + "╯"
	if m.split() {
		bottom = "╰" + strings.Repeat("─", kw) + "┴" + strings.Repeat("─", vw) + "╯"
	}
	return strings.Join(append(append([]string{m.topBorder()}, rows...), borderFG.Render(bottom)), "\n")
}
