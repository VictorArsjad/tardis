package app

import (
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/overlay"
)

var helpHead = lipgloss.NewStyle().Bold(true)

// keyCtx is the mode the keymap's entries depend on.
func (m Model) keyCtx() keymap.Ctx { return keymap.Ctx{Filter: m.keys.Filter() != ""} }

// showOverlay opens b over the current view, or closes the overlay when b is
// nil. It is the one place that sets the dialog flag, so the header refresh
// pauses for every overlay (HEAD-2, dialogOpen).
func (m Model) showOverlay(b *overlay.Box) Model {
	m.over = b
	m.hdr.dialog = b != nil
	return m.fitOverlay()
}

// fitOverlay places the open overlay for the current size.
func (m Model) fitOverlay() Model {
	if m.over != nil {
		b := m.over.Fit(overlay.Rect{W: m.w, H: m.h}, m.frameArea())
		m.over = &b
	}
	return m
}

// frameArea is where the frame is on the screen: an overlay is centred there.
func (m Model) frameArea() overlay.Rect {
	hdr := m.headerView()
	return overlay.Rect{Y: lineCount(hdr), W: m.w, H: m.frameHeight(hdr)}
}

// helpBox is the help modal for the current view (HELP-1). Its rows come from
// the same table as the hint bar (HELP-2).
func (m Model) helpBox() *overlay.Box {
	view := m.nav.top().view
	bs := keymap.For(view, m.keyCtx())
	kw, lw := len("KEY"), len("ACTION")
	for _, b := range bs {
		kw, lw = max(kw, ansi.StringWidth(b.Key)), max(lw, ansi.StringWidth(b.Label))
	}
	row := func(k, a, r string) string {
		return k + strings.Repeat(" ", kw-ansi.StringWidth(k)+2) + a + strings.Repeat(" ", lw-ansi.StringWidth(a)+2) + r
	}
	lines := []string{helpHead.Render(row("KEY", "ACTION", "REDIS COMMAND"))}
	for _, b := range bs {
		lines = append(lines, row(b.Key, b.Label, b.Redis))
	}
	box := overlay.New("Help: "+view.String(), "j/k scroll   Esc close", lines, "esc", "?")
	return &box
}

// overlayKey routes a key press while an overlay is open: the overlay takes
// it, and nothing reaches the view underneath.
func (m Model) overlayKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	key := k.String()
	switch {
	case m.over.Closes(key):
		return m.showOverlay(nil), nil
	case key == "j" || key == "down":
		b := m.over.Scroll(1)
		m.over = &b
	case key == "k" || key == "up":
		b := m.over.Scroll(-1)
		m.over = &b
	}
	return m, nil
}

// dim reports whether the view behind an overlay is dimmed: not under NO_COLOR.
func dim() bool { return os.Getenv("NO_COLOR") == "" }
