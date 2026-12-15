package app

import (
	"context"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/caps"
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
// this file only runs them. Provenance follows the same split: the typed
// command and its bounded rewrite are Raw, while COMMAND INFO and the size
// checks made for it are Auto, so only the helpers can mark a capability.
// A step's reply carries the plan, and the plan the
// generation of the session's `:db` switches, so a reply that comes after one
// is dropped: the command was meant for the database it was typed in, and a
// switch away and back is still a switch.

// rawPlan is a raw command on its way: what the user typed, and the database it
// was typed in.
type rawPlan struct {
	gen   int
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

// infoUnavailable records that COMMAND INFO cannot answer for name, in a copy
// of the session's table: the guard then falls back to its built-in tables.
func (m Model) infoUnavailable(name string) Model {
	info := maps.Clone(m.raw.info)
	if info == nil {
		info = map[string]guard.Info{}
	}
	info[name] = guard.Info{State: guard.InfoUnavailable}
	m.raw.info = info
	return m
}

// unavailableSizeCheck is the first command of a size check whose capability
// the server has refused. A check that cannot run refuses the read; it never
// skips the check or sends the unbounded form.
func (m Model) unavailableSizeCheck(v guard.Verdict) (string, bool) {
	if v.Check == nil {
		return "", false
	}
	for _, args := range v.Check.Cmds {
		if f, name, ok := caps.FeatureOf(args); ok && !m.cap.reg.Available(f) {
			return name, true
		}
	}
	if f, name, ok := caps.FeatureOf(v.Check.Exists); ok && !m.cap.reg.Available(f) {
		return name, true
	}
	return "", false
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
		if !m.cap.reg.Available(caps.CommandInfo) { // refused before: the built-in table decides, with no new lookup
			return m.infoUnavailable(v.Lookup).rawClassify(p, late)
		}
		return m, fetchInfo(m.exec, p, v.Lookup)
	case guard.Refuse:
		return m.rawRefused(p.typed, v)
	case guard.SizeCheck:
		if name, down := m.unavailableSizeCheck(v); down {
			return m.rawRefused(p.typed, guard.Verdict{Kind: guard.Refuse, Reason: msg.RawSizeUnavailable(name)})
		}
		return m, sizeCheck(m.exec, p, v)
	case guard.ConfirmWrite:
		c := confirmContent{cmds: []executor.Cmd{{Args: toAny(v.Args)}}, raw: true, typed: typed}
		if v.Changed {
			c.note = msg.RawDelNote
		}
		return m.rawDialog(c, p, late)
	case guard.TypeBack:
		// Not Confirmed yet: only the Enter that matches the typed text makes it so.
		c := typeBackContent{cmd: executor.Cmd{Args: toAny(v.Args)}, want: v.TypeBack, db: m.db}
		c.notBefore = m.opts.Clock.Now().Add(replyGrace)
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
		if d, ok := c.(confirmContent); ok {
			d.notBefore = m.opts.Clock.Now().Add(replyGrace)
			c = d
		}
	}
	return m.showOverlay(c), nil
}

func sendRaw(exec executor.Executor, args, typed []string) tea.Cmd {
	cmd := executor.Cmd{Args: toAny(args), Raw: true}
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
	if rep.plan.gen != m.raw.gen {
		return m, nil
	}
	return m.rawClassify(rep.plan, true)
}

// sizeCheck measures the value a read would return, in one round trip: the
// size commands, then EXISTS when the check has one.
func sizeCheck(exec executor.Executor, p rawPlan, v guard.Verdict) tea.Cmd {
	var cmds []executor.Cmd
	for _, c := range v.Check.Cmds {
		cmds = append(cmds, executor.Cmd{Args: toAny(c), Auto: true})
	}
	if v.Check.Exists != nil {
		cmds = append(cmds, executor.Cmd{Args: toAny(v.Check.Exists), Auto: true})
	}
	return func() tea.Msg {
		return rawSizedMsg{plan: p, v: v, res: exec.Pipeline(context.Background(), cmds)}
	}
}

// rawSized acts on the size: a small value is read (in its bounded form), a big
// one gets the dialog, a missing key is (nil), a failed check shows the error
// and sends nothing.
func (m Model) rawSized(rep rawSizedMsg) (Model, tea.Cmd) {
	if rep.plan.gen != m.raw.gen {
		return m, nil
	}
	c := rep.v.Check
	for _, r := range rep.res {
		if r.Record.Denied() { // refused by the server: refuse the read in words, and send nothing on
			name := deniedName(r.Record.Full())
			e := raw.RenderError(r.Record.Err())
			body := append([]string{msg.RawSizeUnavailable(name)}, e.Lines...)
			return m.addLines([]string{msg.RawPrompt + clipEcho(executor.Quote(rep.plan.typed))}, body, true), nil
		}
	}
	fail := func(r executor.Result) (Model, tea.Cmd) {
		e := raw.RenderError(r.Record.Err())
		body := append([]string{msg.RawSizeFailed}, e.Lines...)
		return m.addLines([]string{msg.RawPrompt + clipEcho(executor.Quote(rep.plan.typed))}, body, false), nil
	}
	var total int64
	for _, r := range rep.res[:len(c.Cmds)] {
		n, err := sizeOf(r)
		if err != nil {
			return fail(r)
		}
		total += n
	}
	if c.Exists != nil {
		r := rep.res[len(c.Cmds)]
		n, err := sizeOf(r)
		if err != nil {
			return fail(r)
		}
		if n == 0 { // the key is gone: what GET answers, without a read
			return m.addLines([]string{msg.RawPrompt + clipEcho(executor.Quote(rep.plan.typed))}, []string{msg.RawNil}, false), nil
		}
	}
	if total > c.Limit {
		return m.rawLarge(largeReadContent{key: c.Key, keys: c.Keys, field: c.Field, n: total, unit: c.Unit}, rep.plan)
	}
	var typed []string
	if rep.v.Changed {
		typed = rep.plan.typed
	}
	switch {
	case rep.v.After == guard.ConfirmWrite:
		d := confirmContent{cmds: []executor.Cmd{{Args: toAny(rep.v.Args)}}, raw: true, typed: typed}
		return m.rawDialog(d, rep.plan, true)
	case rep.v.Shape != guard.ShapeRaw:
		return m, scanAll(m.exec, rep.v, typed)
	}
	return m, sendRaw(m.exec, rep.v.Args, typed)
}

// scanAll reads HSCAN/SSCAN to cursor 0 and shows the elements as the typed
// command (HGETALL, HKEYS, HVALS, SMEMBERS) would have. The size check said the
// key had up to pageElems elements; it may have grown, so the loop stops at
// pageElems elements and says the view is bounded.
func scanAll(exec executor.Executor, v guard.Verdict, typed []string) tea.Cmd {
	first := slices.Clone(v.Args)
	return func() tea.Msg {
		args := slices.Clone(first)
		var items []any
		var last executor.Result
		var more, repeated bool
		for {
			last = exec.Do(context.Background(), executor.Cmd{Args: toAny(args), Raw: true})
			cursor, page, ok := scanPage(last.Value)
			if last.Err != nil || !ok { // the error, or a reply that is not a page, as Redis said it
				return rawRepliedMsg{res: last, typed: typed, shown: first, repeated: repeated}
			}
			items = append(items, page...)
			if cursor == "0" {
				break
			}
			repeated = true
			if logicalLen(v.Shape, items) >= pageElems {
				more = true
				break
			}
			args[2] = cursor
		}
		res := executor.Result{Reply: executor.Reply{Value: shaped(v.Shape, items)}, Record: last.Record}
		return rawRepliedMsg{res: res, typed: typed, shown: first, repeated: repeated, more: more}
	}
}

const pageElems = 1000 // the paging threshold (VIEW-2); the guard's own is the same number

// scanPage reads an HSCAN/SSCAN reply: [cursor, [elements...]].
func scanPage(v any) (cursor string, items []any, ok bool) {
	l, isList := v.([]any)
	if !isList || len(l) != 2 {
		return "", nil, false
	}
	c, isStr := l[0].(string)
	page, isPage := l[1].([]any)
	return c, page, isStr && isPage
}

func logicalLen(sh guard.Shape, items []any) int {
	if sh == guard.ShapeSMembers {
		return len(items)
	}
	return len(items) / 2 // field, value pairs
}

// shaped is the scan's elements as the typed command's reply.
func shaped(sh guard.Shape, items []any) []any {
	var out []any
	switch sh {
	case guard.ShapeHKeys, guard.ShapeHVals:
		for i := int(sh-guard.ShapeHKeys) % 2; i < len(items); i += 2 {
			out = append(out, items[i])
		}
		return out
	}
	return items
}

func (m Model) rawLarge(c largeReadContent, p rawPlan) (Model, tea.Cmd) {
	if m.cmd.Active() || m.flt.Active() || m.ask.Active() || m.over != nil && !isRawPane(m.over) {
		return m.Show(msg.RawBusy(strings.Join(p.typed, " ")))
	}
	c.notBefore = m.opts.Clock.Now().Add(replyGrace)
	return m.showOverlay(c), nil
}

// deniedName is the command a denied record names, for a refusal line.
func deniedName(full string) string {
	fields := strings.Fields(full)
	if _, name, ok := caps.FeatureOf(fields); ok {
		return name
	}
	if len(fields) >= 2 && strings.EqualFold(fields[0], "MEMORY") && strings.EqualFold(fields[1], "USAGE") {
		return "MEMORY USAGE"
	}
	if len(fields) == 0 {
		return "size command"
	}
	return strings.ToUpper(fields[0])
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
		if msg.IsReadOnlyReplica(res.Err) { // a replica (READ-5): the pane shows the error, and the flash names it
			return m.Show(msg.WriteFailed(res.Err))
		}
		return m, nil
	}
	// Decision (review round B2): a confirmed raw write creates no flash
	// in full mode — the pane and the always-visible command bar are its
	// feedback there. In minimal mode there is no always-visible bar, and
	// the bar's per-flash latch (MIN-3) needs a flash entry to attach to
	// and expire with, so push a short info flash there only: minimal
	// hides it in the header, and the bar shows the raw write until it
	// expires. Latching without a flash would need a second timer.
	var cmds []tea.Cmd
	if m.minimal() {
		var fl tea.Cmd
		m, fl = m.Show(msg.RawDone(res.Record.Display()))
		cmds = append(cmds, fl)
	}
	var load tea.Cmd
	m.keys, load = m.keys.Restart()
	return m, tea.Batch(append([]tea.Cmd{load, m.refresh()}, cmds...)...)
}

// openKeyPaged is the large-read dialog's yes: the key opens in the value pane.
func (m Model) openKeyPaged(name string) (Model, tea.Cmd) {
	m = m.closeOverlay()
	return m.openEntry(keys.Entry{Name: name})
}
