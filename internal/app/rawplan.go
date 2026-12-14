package app

import (
	"context"
	"maps"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/guard"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/raw"
)

// A raw command goes through steps, each a tea.Cmd that ends in a message:
//
//	classify ──Allow────────────▶ send ──▶ rawRepliedMsg
//	   │ ├─Refuse───────────────▶ the pane
//	   │ ├─ConfirmWrite/TypeBack▶ a dialog ──y──▶ send ──▶ wroteMsg (raw)
//	   │ ├─SizeCheck ──▶ rawSizedMsg ──small──▶ send
//	   │ │                            └─large──▶ the large-read dialog ──y──▶ the paged view
//	   │ └─NeedInfo ──▶ rawInfoMsg ──▶ classify again
//
// guard.Classify is the only place that knows which command takes which step;
// this file only runs them. A step's reply carries the plan, so a reply that
// comes after a `:db` is dropped (the command was meant for another database).

// rawPlan is a raw command on its way: what the user typed, and the database it
// was typed in.
type rawPlan struct {
	db    int
	typed []string
}

// rawInfoMsg is the COMMAND INFO reply for a plan.
type rawInfoMsg struct {
	plan rawPlan
	name string
	res  executor.Result
}

// rawSizedMsg is the size check's replies for a plan.
type rawSizedMsg struct {
	plan rawPlan
	v    guard.Verdict
	res  []executor.Result
}

// guard is the classifier set up for the session.
func (m Model) guard() guard.Guard {
	return guard.Guard{DB: m.db, ReadOnly: m.opts.ReadOnly, Info: m.raw.info}
}

// rawClassify takes the next step for p. late is true when a reply, not the
// user's Enter, got us here: a dialog opened then waits out the grace period.
func (m Model) rawClassify(p rawPlan, late bool) (Model, tea.Cmd) {
	v := m.guard().Classify(p.typed)
	var typed []string // what the pane shows as typed, when tardis sends something else
	if v.Changed {
		typed = p.typed
	}
	switch v.Kind {
	case guard.NeedInfo:
		return m, fetchInfo(m.exec, p, v.Lookup)
	case guard.Refuse:
		return m.rawRefused(p.typed, v)
	case guard.SizeCheck:
		return m, sizeCheck(m.exec, p, v)
	case guard.ConfirmWrite:
		c := confirmContent{cmds: []executor.Cmd{{Args: toAny(v.Args)}}, raw: true, typed: typed}
		if v.Changed {
			c.note = msg.RawDelNote
		}
		return m.rawDialog(c, p, late)
	case guard.TypeBack:
		c := typeBackContent{cmd: executor.Cmd{Args: toAny(v.Args), Confirmed: true}, want: v.TypeBack, db: m.db}
		return m.rawDialog(c, p, late)
	}
	return m, sendRaw(m.exec, v.Args, typed)
}

// rawDialog opens a guarded command's dialog. After a reply it never takes the
// screen from the user: when a prompt or another overlay is open, busy is
// flashed and nothing is sent. The raw pane is the one overlay it may replace.
func (m Model) rawDialog(c overlayContent, p rawPlan, late bool) (Model, tea.Cmd) {
	if late {
		if m.cmd.Active() || m.flt.Active() || m.ask.Active() || m.over != nil && !isRawPane(m.over) {
			return m.Show(msg.RawBusy(strings.Join(p.typed, " ")))
		}
		switch d := c.(type) {
		case confirmContent:
			d.notBefore = m.opts.Clock.Now().Add(replyGrace)
			c = d
		case typeBackContent:
			d.notBefore = m.opts.Clock.Now().Add(replyGrace)
			c = d
		}
	}
	return m.showOverlay(c), nil
}

func sendRaw(exec executor.Executor, args, typed []string) tea.Cmd {
	cmd := executor.Cmd{Args: toAny(args)}
	return func() tea.Msg {
		return rawRepliedMsg{res: exec.Do(context.Background(), cmd), typed: typed}
	}
}

// fetchInfo asks the server what it says of a command (RAW-8). It is tardis's
// own call, so it is an auto command.
func fetchInfo(exec executor.Executor, p rawPlan, name string) tea.Cmd {
	return func() tea.Msg {
		res := exec.Do(context.Background(), executor.Cmd{Args: []any{"COMMAND", "INFO", name}, Auto: true})
		return rawInfoMsg{plan: p, name: name, res: res}
	}
}

// rawInfoRead keeps what COMMAND INFO said (for the session) and classifies the
// command again. A failed call, or a reply that is not a description, is kept
// as "unavailable": the built-in list decides, and the server is not asked again.
func (m Model) rawInfoRead(rep rawInfoMsg) (Model, tea.Cmd) {
	in := guard.Info{State: guard.InfoUnavailable}
	if rep.res.Err == nil {
		in = guard.ParseInfo(rep.res.Value)
	}
	info := maps.Clone(m.raw.info)
	if info == nil {
		info = map[string]guard.Info{}
	}
	info[rep.name] = in
	m.raw.info = info
	if rep.plan.db != m.db {
		return m, nil
	}
	return m.rawClassify(rep.plan, true)
}

// sizeCheck measures the value a read would return, in one round trip.
func sizeCheck(exec executor.Executor, p rawPlan, v guard.Verdict) tea.Cmd {
	cmds := make([]executor.Cmd, len(v.Check.Cmds))
	for i, c := range v.Check.Cmds {
		cmds[i] = executor.Cmd{Args: toAny(c), Auto: true}
	}
	return func() tea.Msg {
		return rawSizedMsg{plan: p, v: v, res: exec.Pipeline(context.Background(), cmds)}
	}
}

// rawSized acts on the size: a small value is read (in its bounded form), a big
// one gets the dialog, a failed check shows the error and sends nothing.
func (m Model) rawSized(rep rawSizedMsg) (Model, tea.Cmd) {
	if rep.plan.db != m.db {
		return m, nil
	}
	var total int64
	for _, r := range rep.res {
		n, err := sizeOf(r)
		if err != nil {
			r := raw.RenderError(r.Record.Err())
			body := append([]string{msg.RawSizeFailed}, r.Lines...)
			return m.addLines([]string{msg.RawPrompt + clipEcho(executor.Quote(rep.plan.typed))}, body, false), nil
		}
		total += n
	}
	c := rep.v.Check
	if total <= c.Limit {
		var typed []string
		if rep.v.Changed {
			typed = rep.plan.typed
		}
		return m, sendRaw(m.exec, rep.v.Args, typed)
	}
	return m.rawLarge(largeReadContent{key: c.Key, field: c.Field, n: total, unit: c.Unit}, rep.plan)
}

func (m Model) rawLarge(c largeReadContent, p rawPlan) (Model, tea.Cmd) {
	if m.cmd.Active() || m.flt.Active() || m.ask.Active() || m.over != nil && !isRawPane(m.over) {
		return m.Show(msg.RawBusy(strings.Join(p.typed, " ")))
	}
	c.notBefore = m.opts.Clock.Now().Add(replyGrace)
	return m.showOverlay(c), nil
}

func sizeOf(r executor.Result) (int64, error) {
	if r.Err != nil {
		return 0, r.Err
	}
	if r.Value == nil { // MEMORY USAGE of a key that is gone
		return 0, nil
	}
	return intOf(r)
}

// rawWrote is the outcome of a confirmed raw write: the reply, or the error,
// goes to the pane. The keys and the header are read again, as a write may
// have changed them.
func (m Model) rawWrote(w wroteMsg) (Model, tea.Cmd) {
	res := w.results[len(w.results)-1]
	m, _ = m.rawReplied(rawRepliedMsg{res: res, typed: w.typed})
	if res.Err != nil {
		if f := executor.Classify(res.Err); f != executor.FaultNone {
			// After a timeout or a dropped connection nobody knows whether Redis ran it.
			return m.Show(msg.WriteUncertain(res.Record.Display(), f))
		}
		return m, nil
	}
	var load tea.Cmd
	m.keys, load = m.keys.Restart()
	return m, tea.Batch(load, m.refresh())
}

// openKeyPaged is the large-read dialog's yes: the key opens in the value pane.
func (m Model) openKeyPaged(name string) (Model, tea.Cmd) {
	m = m.closeOverlay()
	return m.openEntry(keys.Entry{Name: name})
}
