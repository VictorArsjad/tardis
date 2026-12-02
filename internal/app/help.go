package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/overlay"
)

var helpHead = lipgloss.NewStyle().Bold(true)

// overlayState is an open overlay: its box and the handler that owns every
// key press while it is open (ctrl-c excepted). The help modal's handler
// scrolls and closes; the confirm dialogs (ticket 15, Yes/No focus) and the
// `:` reply (ticket 18) bring their own.
type overlayState struct {
	box overlay.Box
	key func(Model, tea.KeyPressMsg) (Model, tea.Cmd)
	// rebuild, when set, makes the box's content from the model on every
	// message and resize (the command log); it returns the box and the content
	// line to keep in view, -1 for none.
	rebuild func(Model, overlay.Box) (overlay.Box, int)
}

// keyCtx is the mode and session facts the keymap's rows depend on. Read-only
// mode and the missing capabilities join it with their tickets.
func (m Model) keyCtx() keymap.Ctx { return keymap.Ctx{Filter: m.keys.Filter() != ""} }

// showOverlay opens box over the current view; key handles the keys while it is
// open. With closeOverlay it is the only code that sets the dialog flag, so the
// header refresh pauses for every overlay (HEAD-2, dialogOpen).
func (m Model) showOverlay(box overlay.Box, key func(Model, tea.KeyPressMsg) (Model, tea.Cmd)) Model {
	m.over = &overlayState{box: box, key: key}
	m.hdr.dialog = true
	return m.fitOverlay()
}

// closeOverlay closes the open overlay and lets the header refresh again.
func (m Model) closeOverlay() Model {
	m.over = nil
	m.hdr.dialog = false
	return m
}

// fitOverlay places the open overlay for the current size.
func (m Model) fitOverlay() Model {
	if m.over != nil {
		o := *m.over
		reveal := -1
		if o.rebuild != nil {
			o.box, reveal = o.rebuild(m, o.box)
		}
		o.box = o.box.Fit(overlay.Rect{W: m.w, H: m.h}, m.frameArea())
		if reveal >= 0 {
			o.box = o.box.Reveal(reveal)
		}
		m.over = &o
	}
	return m
}

// frameArea is where the frame is on the screen: an overlay is centred there.
func (m Model) frameArea() overlay.Rect {
	hdr := m.headerView()
	return overlay.Rect{Y: lineCount(hdr), W: m.w, H: m.frameHeight(hdr)}
}

// helpBox is the help modal for the current view (HELP-1). Its rows come from
// the same table as the hint bar (HELP-2); a row the server cannot serve says
// so in the Redis column (CAP-4).
func (m Model) helpBox() overlay.Box {
	view := m.nav.top().view
	rows := keymap.For(view, m.keyCtx())
	kw, lw := len("KEY"), len("ACTION")
	for _, r := range rows {
		kw, lw = max(kw, ansi.StringWidth(r.Key)), max(lw, ansi.StringWidth(r.Label))
	}
	row := func(k, a, r string) string {
		return k + strings.Repeat(" ", kw-ansi.StringWidth(k)+2) + a + strings.Repeat(" ", lw-ansi.StringWidth(a)+2) + r
	}
	lines := []string{helpHead.Render(row("KEY", "ACTION", "REDIS COMMAND"))}
	for _, r := range rows {
		lines = append(lines, row(r.Key, r.Label, r.RedisText()))
	}
	return overlay.New("Help: "+view.String(), "j/k scroll   Esc close", lines, "esc", "?")
}

// scrollKey is the part of an overlay's key handling that any scrolling
// overlay shares: j/k and the arrows move the content.
func scrollKey(m Model, k tea.KeyPressMsg) Model {
	o := *m.over
	switch k.String() {
	case "j", "down":
		o.box = o.box.Scroll(1)
	case "k", "up":
		o.box = o.box.Scroll(-1)
	}
	m.over = &o
	return m
}

// helpKey is the help modal's handler: Esc or ? close it, j/k scroll, and no
// other key does anything.
func helpKey(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.over.box.Closes(k.String()) {
		return m.closeOverlay(), nil
	}
	return scrollKey(m, k), nil
}
