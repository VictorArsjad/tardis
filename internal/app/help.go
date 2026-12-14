package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/overlay"
)

// overlayContent is what an overlay shows and how it behaves. Rebuild makes
// the box from the model, on open and again on every message and resize, so
// the box always reflects the model (the command log's rows); it keeps no
// state of its own besides what the model holds. Key handles every key press
// while the overlay is open (ctrl-c excepted). The help modal scrolls and
// closes; the confirm dialogs (ticket 15, Yes/No focus) and the `:` reply
// (ticket 18) bring their own.
type overlayContent interface {
	Key(Model, tea.KeyPressMsg) (Model, tea.Cmd)
	Rebuild(Model) overlay.Box
}

// overlayState is an open overlay: its content and the box last built from it.
type overlayState struct {
	box     overlay.Box
	content overlayContent
}

// keyCtx is the mode and session facts the keymap's rows depend on. Read-only
// mode and the missing capabilities join it with their tickets.
func (m Model) keyCtx() keymap.Ctx {
	return keymap.Ctx{Filter: m.keys.Filter() != "", ValueType: m.openType(), Caps: m.cap.reg.Reasons(), ReadOnly: m.opts.ReadOnly, Minimal: m.minimal()}
}

// showOverlay opens content over the current view. With closeOverlay it is
// the only code that sets the dialog flag, so the header refresh pauses for
// every overlay (HEAD-2, dialogOpen).
func (m Model) showOverlay(c overlayContent) Model {
	m.over = &overlayState{content: c}
	m.hdr.dialog = true
	return m.fitOverlay()
}

// closeOverlay closes the open overlay and lets the header refresh again.
func (m Model) closeOverlay() Model {
	m.over = nil
	m.hdr.dialog = false
	return m
}

// fitOverlay rebuilds the open overlay from the model and places it for the
// current size, keeping its scroll.
func (m Model) fitOverlay() Model {
	if m.over != nil {
		o := *m.over
		area := m.frameArea()
		if p, ok := o.content.(overlayPlacer); ok {
			area = p.Area(m)
		}
		o.box = o.content.Rebuild(m).ScrollLike(o.box).Fit(overlay.Rect{W: m.w, H: m.h}, area)
		m.over = &o
	}
	return m
}

// frameArea is where the frame is on the screen: an overlay is centred there.
func (m Model) frameArea() overlay.Rect {
	minimal := m.minimal()
	hdr := m.headerView(minimal)
	return overlay.Rect{Y: lineCount(hdr), W: m.w, H: m.frameHeight(hdr, minimal)}
}

// helpContent is the help modal.
type helpContent struct{}

// Rebuild is the help modal for the current view (HELP-1). Its rows come from
// the same table as the hint bar (HELP-2); a row the server cannot serve says
// so in the Redis column (CAP-4).
func (helpContent) Rebuild(m Model) overlay.Box {
	view := m.nav.top().view
	rows := keymap.For(view, m.keyCtx())
	kw, lw := len("KEY"), len("ACTION")
	for _, r := range rows {
		kw, lw = max(kw, ansi.StringWidth(r.Key)), max(lw, ansi.StringWidth(r.Label))
	}
	row := func(k, a, r string) string {
		return k + strings.Repeat(" ", kw-ansi.StringWidth(k)+2) + a + strings.Repeat(" ", lw-ansi.StringWidth(a)+2) + r
	}
	lines := []string{m.sty.Bold.Render(row("KEY", "ACTION", "REDIS COMMAND"))}
	if m.opts.ReadOnly { // READ-1: said once, near the top; the rows are already gone
		lines = append([]string{msg.ReadOnlyHelpNote, ""}, lines...)
	}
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

// Key: Esc or ? close the modal, j/k scroll, and no other key does anything.
func (helpContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	if m.over.box.Closes(k.String()) {
		return m.closeOverlay(), nil
	}
	return scrollKey(m, k), nil
}
