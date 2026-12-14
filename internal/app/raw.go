package app

import (
	"context"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/guard"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/overlay"
	"github.com/VictorArsjad/tardis/internal/raw"
	"github.com/VictorArsjad/tardis/internal/theme"
)

// The raw command pane (RAW-1) is an overlay with the session's raw exchanges:
// each command echoed, then its reply drawn like redis-cli (RAW-3). A `:` line
// that is not an internal command lands here (RAW-4). What may be sent is
// guard.Classify's decision; this file only acts on the verdict.

// Limits on what the pane keeps: the oldest exchanges are dropped first. The
// byte cap is soft: the newest exchange always stays, so one reply of up to
// 1,000 items of 4 KB each can take the pane over it until the next exchange.
const (
	maxExchanges = 200
	maxRawBytes  = 1 << 20
	maxEchoBytes = 1024 // a very long argument is cut in the echo; the log has the command
)

// exchange is one command and what came of it, as lines ready to draw.
type exchange struct {
	lines   []string // the echo first
	refused bool     // the lines after the echo are a refusal
	size    int      // bytes in lines
}

// namesFetch is where the COMMAND DOCS lookup for Tab completion stands.
type namesFetch int

const (
	namesIdle namesFetch = iota // no Tab yet
	namesLoading
	namesDone // answered, or failed: it is not asked again
)

// rawState is what the raw command pane remembers for the session.
type rawState struct {
	ex    []exchange
	bytes int
	fetch namesFetch
	names []string // upper-case names from COMMAND DOCS; nil: the built-in list serves
	// info is what COMMAND INFO said of each command name typed so far
	// (RAW-8), by lower-case name. It is replaced, never changed in place,
	// so a copy of the model keeps the table it had.
	info map[string]guard.Info
	// gen counts the `:db` switches: a reply for a command typed before one
	// is dropped, even when the database number is the same again.
	gen int
}

// rawRepliedMsg is a sent raw command's result. typed is the command as the
// user typed it when tardis sent another (DEL as UNLINK, GET as GETRANGE), else nil.
type rawRepliedMsg struct {
	res   executor.Result
	typed []string
	// shown, when not nil, is the command the `→` line names instead of the
	// record's (a scan repeated to cursor 0 names its first call); repeated
	// says it was repeated, and more that it was cut before cursor 0.
	shown    []string
	repeated bool
	more     bool
}

// namesMsg is the COMMAND DOCS reply.
type namesMsg struct{ res executor.Result }

// runRaw handles a `:` line that is not an internal command.
func (m Model) runRaw(line string) (Model, tea.Cmd) {
	args, err := raw.Tokenize(line)
	if err != nil {
		return m.Show(msg.RawParseFailed(err))
	}
	if len(args) == 0 {
		return m, nil
	}
	if executor.Redacts(args) {
		m.cmd = m.cmd.Forget() // the log shows ***; ↑ must not show the password
	}
	return m.rawClassify(rawPlan{gen: m.raw.gen, typed: args}, false)
}

// rawRefused shows a refusal in the pane: the record of the refusal, the reason,
// then what to do instead.
func (m Model) rawRefused(args []string, v guard.Verdict) (Model, tea.Cmd) {
	cmd := executor.Cmd{Args: toAny(args)}
	rec := m.exec.Refuse(cmd, v.Reason)
	width := max(m.w-6-2-2, 8) // box inner width, minus the "✗ " column
	var body []string
	for i, l := range strings.Split(ansi.Wordwrap(rec.Err(), width, ""), "\n") {
		if i == 0 {
			l = msg.RawRefusedLine(l)
		} else {
			l = "  " + l
		}
		body = append(body, l)
	}
	if v.Hint != "" {
		for _, l := range strings.Split(ansi.Wordwrap(v.Hint, width, ""), "\n") {
			body = append(body, "  "+l)
		}
	}
	return m.addExchange(rec, nil, body, true), nil
}

func toAny(args []string) []any {
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = a
	}
	return out
}

// rawReplied draws a sent command's reply in the pane.
func (m Model) rawReplied(rep rawRepliedMsg) (Model, tea.Cmd) {
	r := raw.Render(rep.res.Value)
	if text, ok := rep.res.Value.(string); ok && isTextCommand(rep.res.Record.Full()) {
		r = raw.RenderText(text)
	}
	if rep.res.Err != nil {
		r = raw.RenderError(rep.res.Record.Err()) // the recorded text: the session secret is masked
	}
	body := r.Lines
	if r.Truncated {
		body = append(slices.Clone(body), msg.RawTruncated)
	}
	if rep.more {
		body = append(slices.Clone(body), msg.RawBoundedMore)
	}
	if rep.shown != nil {
		arrow := msg.RawRewritten + clipEcho(executor.Quote(rep.shown))
		if rep.repeated {
			arrow += msg.RawScanRepeated
		}
		return m.addLines([]string{msg.RawPrompt + clipEcho(executor.Quote(rep.typed)), arrow}, body, false), nil
	}
	return m.addExchange(rep.res.Record, rep.typed, body, false), nil
}

// isTextCommand reports the commands whose reply is a text for people, not a
// value: INFO. The pane draws their lines unquoted, as redis-cli does.
func isTextCommand(full string) bool {
	name, _, _ := strings.Cut(full, " ")
	return strings.EqualFold(name, "INFO")
}

// addExchange keeps the exchange, drops what exceeds the limits, and shows the
// pane with the new exchange at its top (the reply's end if it is short).
//
// typed, when not nil, is the command the user typed: it is the echo, and the
// record's command follows it as `→ command` (the one tardis sent).
func (m Model) addExchange(rec executor.Record, typed, body []string, refused bool) Model {
	echo := []string{msg.RawPrompt + clipEcho(rec.Quoted())}
	if typed != nil {
		echo = []string{msg.RawPrompt + clipEcho(executor.Quote(typed)), msg.RawRewritten + clipEcho(rec.Quoted())}
	}
	return m.addLines(echo, body, refused)
}

// addLines is addExchange for an echo that is not a record's: a command that
// was never sent as such (a failed size check).
func (m Model) addLines(echo, body []string, refused bool) Model {
	e := exchange{lines: append(slices.Clone(echo), body...), refused: refused}
	for _, l := range e.lines {
		e.size += len(l)
	}
	ex := slices.Clone(m.raw.ex)
	ex = append(ex, e)
	total := m.raw.bytes + e.size
	for len(ex) > 1 && (len(ex) > maxExchanges || total > maxRawBytes) {
		total -= ex[0].size
		ex = ex[1:]
	}
	m.raw.ex, m.raw.bytes = ex, total
	switch {
	case m.over == nil:
		m = m.showOverlay(rawContent{})
	case isRawPane(m.over):
		m = m.fitOverlay()
	default:
		return m // another overlay owns the screen; the exchange waits in the pane
	}
	o := *m.over
	o.box = o.box.ScrollTo(m.raw.start(len(ex) - 1))
	m.over = &o
	return m
}

func isRawPane(o *overlayState) bool {
	_, ok := o.content.(rawContent)
	return ok
}

// clipEcho cuts the echoed command at maxEchoBytes.
func clipEcho(s string) string {
	if len(s) <= maxEchoBytes {
		return s
	}
	return layout.CutBytes(s, maxEchoBytes) + msg.RawCut
}

// rows is how many lines the pane has: the exchanges' lines, and a blank line
// between each two.
func (s rawState) rows() int {
	n := max(len(s.ex)-1, 0)
	for _, e := range s.ex {
		n += len(e.lines)
	}
	return n
}

// start is the pane row where exchange k begins.
func (s rawState) start(k int) int {
	n := 0
	for _, e := range s.ex[:k] {
		n += len(e.lines) + 1
	}
	return n
}

// at is pane row i, styled: the echo bold, a refusal in the error colour.
func (s rawState) at(i int, sty theme.Styles) string {
	for _, e := range s.ex {
		switch {
		case i < len(e.lines):
			switch {
			case i == 0:
				return sty.Bold.Render(e.lines[0])
			case e.refused:
				return sty.Fail.Render(e.lines[i])
			}
			return e.lines[i]
		case i == len(e.lines):
			return ""
		}
		i -= len(e.lines) + 1
	}
	return ""
}

// rawContent is the raw command pane overlay.
type rawContent struct{}

// Rebuild is the pane for the current exchanges. The box is as wide as the
// screen allows: replies are cut to it, not wrapped.
func (rawContent) Rebuild(m Model) overlay.Box {
	inner := max(m.w-6, 1)
	footer := keymap.FooterLine(keymap.RawPane, keymap.Ctx{})
	return overlay.New(msg.RawTitle, footer+strings.Repeat(" ", max(inner-len(footer), 0)), nil).
		WithRows(m.raw.rows(), func(i int) string { return m.raw.at(i, m.sty) })
}

// Key: the raw pane's keymap table decides what a key asks for.
func (rawContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	a, _ := keymap.Match(keymap.RawPane, keymap.Ctx{}, k.String())
	o := *m.over
	switch a {
	case keymap.CloseRaw:
		return m.closeOverlay(), nil
	case keymap.Command: // the pane stays; Enter or Esc at the prompt returns here
		m.cmd = m.cmd.Open()
	case keymap.MoveDown:
		o.box = o.box.Scroll(1)
	case keymap.MoveUp:
		o.box = o.box.Scroll(-1)
	case keymap.Top:
		o.box = o.box.ScrollTo(0)
	case keymap.Bottom:
		o.box = o.box.ScrollTo(m.raw.rows())
	case keymap.PageDown:
		o.box = o.box.Page(1)
	case keymap.PageUp:
		o.box = o.box.Page(-1)
	}
	m.over = &o
	return m, nil
}

// fetchNames asks the server for its command names (RAW-2), once per session.
// It is tardis's own call, so it is an auto command.
func (m Model) fetchNames() tea.Cmd {
	return func() tea.Msg {
		return namesMsg{m.exec.Do(context.Background(), executor.Cmd{Args: []any{"COMMAND", "DOCS"}, Auto: true})}
	}
}

// namesLoaded keeps the names COMMAND DOCS returned; an error (Redis before
// 7.0 has no COMMAND DOCS) or an empty answer leaves the built-in list.
func (m Model) namesLoaded(rep namesMsg) (Model, tea.Cmd) {
	m.raw.fetch = namesDone
	if rep.res.Err != nil {
		return m, nil
	}
	var names []string
	for _, n := range raw.CommandNames(rep.res.Value) {
		names = append(names, strings.ToUpper(n))
	}
	if len(names) > 0 {
		m.raw.names = names
	}
	return m, nil
}

// rawNames are the command names that complete text, in upper case.
func (m Model) rawNames(text string) []string {
	src := m.raw.names
	if src == nil {
		src = raw.CommonNames
	}
	up := strings.ToUpper(text)
	var out []string
	for _, n := range src {
		if strings.HasPrefix(n, up) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}
