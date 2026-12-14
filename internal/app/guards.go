package app

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/overlay"
)

// The two dialogs of the guarded raw commands (RAW-5). Both are overlays of the
// same family as the confirm dialog: a box with indented, wrapped lines and a
// footer built from the keymap.

// dialogBody wraps each text to the box and indents it; a "" is a blank line.
func dialogBody(m Model, texts ...string) []string {
	wrapW := max(10, m.w-12)
	var lines []string
	for _, text := range texts {
		if text == "" {
			lines = append(lines, "")
			continue
		}
		for _, l := range strings.Split(ansi.Wrap(text, wrapW, ""), "\n") {
			lines = append(lines, confirmIndent+l)
		}
	}
	return lines
}

// typeBackContent is the dialog of FLUSHDB and FLUSHALL: the command runs only
// when the user types want (db0, or all) exactly. Enter with anything else,
// and Esc, cancel; nothing is sent either way.
type typeBackContent struct {
	cmd  executor.Cmd // the command to send, Confirmed
	want string
	db   int
	text string // typed so far
	// notBefore is the time before which Enter is ignored, as for the confirm
	// dialog that a reply opened (replyGrace).
	notBefore time.Time
}

func (c typeBackContent) Rebuild(m Model) overlay.Box {
	name := fmt.Sprint(c.cmd.Args[0])
	sent := make([]string, len(c.cmd.Args))
	for i, a := range c.cmd.Args {
		sent[i] = fmt.Sprint(a)
	}
	lines := []string{""}
	lines = append(lines, dialogBody(m,
		msg.FlushWarning(name, fmt.Sprintf("db%d", c.db)), "",
		msg.TypeBackSends(cmdText(c.cmd)), "")...)
	lines = append(lines, confirmIndent+msg.TypeBackAsk(c.want)+c.text+"█", "")
	return overlay.New(msg.TypeBackTitle, keymap.FooterLine(keymap.TypeBack, keymap.Ctx{}), lines)
}

func (c typeBackContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		return m.closeOverlay(), nil
	case "enter":
		switch {
		case m.opts.Clock.Now().Before(c.notBefore) || m.writing:
			return m, nil // too soon after the dialog opened, as for y in the confirm dialog
		case c.text != c.want:
			return m.closeOverlay(), nil
		}
		m.writing = true
		cmd := c.cmd
		cmd.Confirmed = true // the one place a flush gets it: the user typed the name back
		send := confirmContent{cmds: []executor.Cmd{cmd}, raw: true}
		return m.closeOverlay(), send.send(m.exec, m.db)
	case "backspace":
		if r := []rune(c.text); len(r) > 0 {
			c.text = string(r[:len(r)-1])
		}
	case "ctrl+u":
		c.text = ""
	default:
		if k.Text == "" {
			return m, nil
		}
		c.text += k.Text
	}
	o := *m.over
	o.content = c
	m.over = &o
	return m.fitOverlay(), nil
}

// largeReadContent is the dialog for a raw read of a value over the paging
// threshold: it says how big the value is and offers the paged view.
type largeReadContent struct {
	key, field string
	keys       []string // several keys read together: their names, in order
	n          int64
	unit       string
	notBefore  time.Time
}

func (c largeReadContent) Rebuild(m Model) overlay.Box {
	lines := []string{""}
	size := msg.TooBig(c.key, c.field, c.n, c.unit)
	if len(c.keys) > 1 {
		size = msg.TooBigTogether(c.keys, c.n, c.unit)
	}
	lines = append(lines, dialogBody(m, size, msg.LargeReadWarning, "", msg.LargeReadAsk)...)
	lines = append(lines, "")
	return overlay.New(msg.LargeReadTitle, keymap.FooterLine(keymap.LargeRead, keymap.Ctx{}), lines)
}

func (c largeReadContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch a, _ := keymap.Match(keymap.LargeRead, keymap.Ctx{}, k.String()); a {
	case keymap.ConfirmYes:
		if m.opts.Clock.Now().Before(c.notBefore) {
			return m, nil
		}
		return m.openKeyPaged(c.key)
	case keymap.ConfirmNo:
		return m.closeOverlay(), nil
	}
	return m, nil
}
