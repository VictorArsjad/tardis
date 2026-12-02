package app

import (
	"fmt"

	"charm.land/lipgloss/v2"

	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/layout"
)

const (
	borderCells = 2 // cells the frame's border takes, across and down
	barRows     = 2 // the hint bar and the command bar under the frame
)

var (
	borderColor = lipgloss.Color("240")
	borderFG    = lipgloss.NewStyle().Foreground(borderColor)
	// frameStyle draws the sides and bottom of the frame; topBorder draws the top.
	frameStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder(), false, true, true).BorderForeground(borderColor)
)

// frameHeight is the frame's height, borders included, on the screen under the
// header hdr and above the bars. It never drops below one body line.
func (m Model) frameHeight(hdr string) int {
	return max(borderCells+1, m.h-lineCount(hdr)-barRows)
}

// bodySize is the room inside the frame, what the keys list draws in.
func (m Model) bodySize() (w, h int) {
	return max(1, m.w-borderCells), m.frameHeight(m.headerView()) - borderCells
}

// topBorder is the frame's top line: the database title, scanning… while a
// SCAN page is loading (KEYS-12) and, while one is showing, the current flash
// (HELP-5). Titles that do not fit are cut from the end, so the flash goes
// first. It is the one owner of the top border; pane titles (ticket 08) are
// added here.
func (m Model) topBorder() string {
	title := fmt.Sprintf("db%d", m.db)
	if f := m.keys.Filter(); f != "" {
		title += " › " + keys.EscapeName(f) // as typed; control bytes are made safe to draw
	}
	titles := []string{title}
	if m.keys.Scanning() {
		titles = append(titles, "scanning…")
	}
	if f, ok := m.hdr.flash.Front(); ok {
		look := flashLooks[f.Level]
		titles = append(titles, look.style.Render(look.icon+" "+f.Text))
	}
	return layout.TopBorder(m.w, borderFG.Render, titles...)
}

// frame is the bordered body, height screen lines including both borders.
func (m Model) frame(height int) string {
	return m.topBorder() + "\n" + frameStyle.Width(m.w).Height(height-1).MaxHeight(height-1).Render(m.keys.View())
}
