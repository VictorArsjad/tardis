package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/overlay"
	"github.com/VictorArsjad/tardis/internal/textarea"
	"github.com/VictorArsjad/tardis/internal/value"
)

// The editor (EDIT-9) is a text-area overlay over the value pane. It is
// reusable: a ticket that edits text (17's list items, set members, zset
// members) builds an editorContent with its own title and write. The editor
// holds the text; ctrl-s hands the exact bytes to its write, which returns the
// confirm dialog's content, so nothing is sent before the user has read the
// command (EDIT-1). Esc cancels without a question: nothing was sent.
//
// The text saved is exactly the text in the area, as UTF-8 bytes: no
// trimming, no newline changes (VIEW-11, AC-11). The one exception is a pasted
// lone CR, which becomes LF (Paste).
type editorContent struct {
	ta    textarea.Area
	title string
	orig  []byte // what the text was when the editor opened
	// fresh is for new text (a field being added): saving it is a change even
	// when it equals the empty start, so "unchanged" does not apply.
	fresh bool
	// json asks for the EDIT-10 warning: value.Detect told the text as JSON
	// when it was read.
	json bool
	// write builds the dialog for the new text; the editor is its way back
	// (n in the dialog returns to the editor with the text as typed).
	write func(m Model, text []byte) confirmContent
}

// The size of the box around the text area, from the screen area it is
// centred in: the overlay keeps a margin of one cell around a box, a border and
// a cell of padding on each side, a top and bottom border and a footer row,
// and the row under the text for the JSON warning.
const (
	editorMargin   = 1 // overlay's margin on each side of a box
	editorBoxW     = 4 // left and right border and padding
	editorBoxH     = 3 // top border, footer, bottom border
	editorWarnRows = 1
	editorMinW     = 20
)

// size is the text area's size for the model's screen.
func (e editorContent) size(m Model) (w, h int) {
	area := m.editorArea()
	return max(editorMinW, area.W-2*editorMargin-editorBoxW), max(1, area.H-2*editorMargin-editorBoxH-editorWarnRows)
}

// editorArea is where the box is centred: the value pane (the whole frame
// when the panes are not side by side).
func (m Model) editorArea() overlay.Rect {
	area := m.frameArea()
	if lay := m.layout(); lay.mode == modeSplit {
		area.X = 1 + lay.keysW + 1 // border, keys pane, divider
		area.W = lay.valueW
	}
	return area
}

// editSpec is what an edit gives the editor.
type editSpec struct {
	Title string
	Text  []byte // what the area starts with
	// Fresh is for new text (a field being added): saving it is a change even
	// when it equals the empty start, so "unchanged" does not apply.
	Fresh bool
	// Write builds the dialog for the new text.
	Write func(m Model, text []byte) confirmContent
}

// newEditor opens the editor on spec. The JSON warning (EDIT-10) applies to
// text that value.Detect tells as JSON when it was read: the element being
// edited, not the pane's format.
func newEditor(m Model, spec editSpec) editorContent {
	e := editorContent{title: spec.Title, orig: bytes.Clone(spec.Text), fresh: spec.Fresh, write: spec.Write}
	e.json = !spec.Fresh && value.Detect(spec.Text) == value.JSON
	w, h := e.size(m)
	e.ta = textarea.New(string(spec.Text), w, h)
	return e
}

// Rebuild is the box: the text in view, then the JSON warning row if the text
// is not valid JSON and was meant to be, and the footer from the keymap.
func (e editorContent) Rebuild(m Model) overlay.Box {
	w, h := e.size(m)
	rows := e.ta.Resize(w, h).View()
	warn := strings.Repeat(" ", w)
	if line, bad := e.jsonProblem(); bad {
		warn = ansi.Truncate(m.flashLook(flash.Warn).style.Render(msg.JSONInvalid(line)), w, "…")
	}
	return overlay.New(e.title, keymap.FooterLine(keymap.Editor, m.keyCtx()), append(rows, warn))
}

// Area is where Fit centres the box (see overlayPlacer).
func (e editorContent) Area(m Model) overlay.Rect { return m.editorArea() }

// jsonProblem reports whether the warning applies, and the line of the first
// error. Empty text is not valid JSON either.
func (e editorContent) jsonProblem() (line int, bad bool) {
	if !e.json {
		return 0, false
	}
	text := e.ta.Text()
	var raw json.RawMessage
	err := json.Unmarshal([]byte(text), &raw)
	if err == nil {
		return 0, false
	}
	var syn *json.SyntaxError
	at := len(text)
	if errors.As(err, &syn) {
		at = int(max(0, min(syn.Offset, int64(len(text)))))
	}
	return 1 + strings.Count(text[:max(0, at-1)], "\n"), true
}

// Key: ctrl-s saves, Esc cancels, every other key edits the text.
func (e editorContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch a, _ := keymap.Match(keymap.Editor, m.keyCtx(), k.String()); a {
	case keymap.EditSave:
		return e.save(m)
	case keymap.EditCancel:
		return m.closeOverlay(), nil
	}
	w, h := e.size(m)
	e.ta = e.ta.Resize(w, h).Key(k.String(), k.Text)
	return m.keepOverlay(e), nil
}

// Paste inserts pasted text verbatim, with one exception: a lone CR becomes
// LF, as some terminals send CR for a line break; CRLF stays as it is (the
// bytes the user pasted are the bytes saved). Bubble Tea drops a pasted U+FFFD
// (an invalid byte) before the text reaches us, so the editor can never hold
// one that did not come from a typed or valid character.
func (e editorContent) Paste(m Model, text string) (Model, tea.Cmd) {
	w, h := e.size(m)
	e.ta = e.ta.Resize(w, h).Insert(loneCRToLF(text))
	return m.keepOverlay(e), nil
}

// save is ctrl-s: unchanged text is not written; otherwise the dialog opens
// with the editor behind it.
func (e editorContent) save(m Model) (Model, tea.Cmd) {
	text := []byte(e.ta.Text())
	if !e.fresh && bytes.Equal(text, e.orig) {
		m = m.closeOverlay()
		return m.Show(msg.Unchanged())
	}
	c := e.write(m, text)
	c.back = e
	c.notBefore = m.opts.Clock.Now().Add(replyGrace) // the key that closed the editor's typing must not confirm
	return m.closeOverlay().showOverlay(c), nil
}

// pasteTaker is an overlay that takes pasted text.
type pasteTaker interface {
	Paste(Model, string) (Model, tea.Cmd)
}

// overlayPlacer is an overlay that wants to be centred somewhere other than
// the whole frame.
type overlayPlacer interface {
	Area(Model) overlay.Rect
}

// keepOverlay replaces the open overlay's content, keeping the box.
func (m Model) keepOverlay(c overlayContent) Model {
	o := *m.over
	o.content = c
	m.over = &o
	return m
}

// loneCRToLF turns each CR that is not followed by LF into LF.
func loneCRToLF(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' && (i+1 == len(s) || s[i+1] != '\n') {
			b.WriteByte('\n')
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
