package app

import (
	"math"
	"sort"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/overlay"
	"github.com/VictorArsjad/tardis/internal/theme"
)

// The command log (CMD-2..6) is an overlay over the current view. It keeps no
// records of its own: the executor's ring (executor.HistoryCap) is the cap
// (CMD-4), and every message that reaches the model re-reads it, so commands
// that finish while the log is open appear (the selection stays on its row).

// Column widths of a log row; the command takes what the box leaves.
const (
	logTimeW, logStW, logItemsW, logLatW, logAutoW = 8, 2, 5, 8, 4
	logGaps                                        = 5 * 2
	logFixed                                       = logTimeW + logStW + logItemsW + logLatW + logAutoW + logGaps
	logMinCmdW                                     = 8
)

// maxCopyBytes caps what `y` puts in an OSC52 sequence: terminals refuse
// payloads over about 100,000 bytes of base64, which is 74,000 bytes of command.
const maxCopyBytes = 74_000

// logState is what the log remembers: whether auto commands are hidden (kept
// for the session, also when the log is closed) and the selected record by its
// Seq, so the selection stays on its record when the ring drops older ones.
type logState struct {
	hideAuto bool
	sel      uint64 // a record's Seq; none that old or new exists: the nearest row is selected
}

func (m Model) logCtx() keymap.Ctx { return keymap.Ctx{HideAuto: m.lg.hideAuto} }

// logRows is the history as the log lists it: the records and, of those, the
// ones shown (auto commands may be hidden).
type logRows struct {
	recs  []executor.Record
	shown []int // indexes into recs, oldest first
}

func (m Model) logRows() logRows {
	recs := m.exec.Records()
	shown := make([]int, 0, len(recs))
	for i, r := range recs {
		if !(m.lg.hideAuto && r.Auto) {
			shown = append(shown, i)
		}
	}
	return logRows{recs, shown}
}

// rec is the record of row k.
func (v logRows) rec(k int) executor.Record { return v.recs[v.shown[k]] }

// row is the row that holds seq, or the nearest one: the next newer, else the
// newest. -1 when no row is listed.
func (v logRows) row(seq uint64) int {
	if len(v.shown) == 0 {
		return -1
	}
	return min(sort.Search(len(v.shown), func(k int) bool { return v.rec(k).Seq >= seq }), len(v.shown)-1)
}

// showLog opens the log on the newest command.
func (m Model) showLog() Model {
	m.lg.sel = math.MaxUint64 // the newest row
	return m.showOverlay(logContent{})
}

// logContent is the command log overlay.
type logContent struct{}

// Key is the log's key handler. The log's keymap table decides what a key
// asks for.
func (logContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	v := m.logRows()
	row := v.row(m.lg.sel)
	if row >= 0 {
		m.lg.sel = v.rec(row).Seq
	}
	a, _ := keymap.Match(keymap.Log, m.logCtx(), k.String())
	var cmd tea.Cmd
	switch a {
	case keymap.CloseLog:
		return m.closeOverlay(), nil
	case keymap.MoveDown:
		row = min(row+1, len(v.shown)-1)
	case keymap.MoveUp:
		if row >= 0 {
			row = max(row-1, 0)
		}
	case keymap.Top:
		row = min(0, len(v.shown)-1)
	case keymap.Bottom:
		row = len(v.shown) - 1
	case keymap.ToggleAuto: // a hidden selected row hands the selection to the next listed one
		m.lg.hideAuto = !m.lg.hideAuto
		v = m.logRows()
		row = v.row(m.lg.sel)
	case keymap.Copy:
		if row >= 0 {
			m, cmd = m.copyCommand(v.rec(row))
		}
	}
	if row >= 0 {
		m.lg.sel = v.rec(row).Seq
	}
	return m, cmd
}

// copyCommand copies r in the form redis-cli reads (CMD-5) with OSC52, unless
// it is too big for a terminal to accept: then it says so and copies nothing.
func (m Model) copyCommand(r executor.Record) (Model, tea.Cmd) {
	q := r.Quoted() // the whole command, password redacted (CMD-6)
	return m.copyText(q, msg.CopyTooLong(len(q)))
}

// copyText copies text with OSC52 and flashes "copied", unless it is over the
// cap: then it flashes tooLong and copies nothing. The log's `y` and the key
// actions' `y` share it.
func (m Model) copyText(text string, tooLong flash.Message) (Model, tea.Cmd) {
	if len(text) > maxCopyBytes {
		return m.Show(tooLong)
	}
	m, fl := m.Show(msg.Copied())
	return m, tea.Batch(tea.SetClipboard(text), fl)
}

// Rebuild builds the log box from the executor's records at the current
// width. Rows are made only when drawn, so a key press costs the same with
// 5,000 records as with 50.
func (logContent) Rebuild(m Model) overlay.Box {
	v := m.logRows()
	row := v.row(m.lg.sel)
	inner := max(m.w-6, 1) // the box's border, padding and a margin on both sides
	stW := logStWidth(m.opts.Theme)
	cmdW := max(inner-logFixed-(stW-logStW), logMinCmdW)
	title := "Command log (session)"
	if m.lg.hideAuto {
		title += m.opts.Theme.Text(" · auto hidden")
	}
	head := layout.Fit(logCols("TIME", "COMMAND", "ST", "ITEMS", "LATENCY", "", cmdW, stW), inner)
	at := func(k int) string {
		if len(v.shown) == 0 {
			return msg.NoCommands
		}
		line := layout.Fit(logLine(v.rec(k), cmdW, m.opts.Theme), inner)
		if k == row {
			line = m.sty.Sel.Render(line)
		}
		return line
	}
	return overlay.New(title, keymap.FooterLine(keymap.Log, m.logCtx()), nil).
		WithHead(head).WithRows(max(len(v.shown), 1), at).Keep(max(row, 0))
}

// logStWidth is the ST column: "ok" and "ERR" are wider than ✓ and ✗.
func logStWidth(th theme.Theme) int {
	if th.ASCII {
		return 3
	}
	return logStW
}

// logCols lays out one row's columns.
func logCols(tm, cmd, st, items, lat, auto string, cmdW, stW int) string {
	return layout.Fit(tm, logTimeW) + "  " + layout.Fit(cmd, cmdW) + "  " + layout.Fit(st, stW) + "  " +
		layout.Fit(items, logItemsW) + "  " + layout.Fit(lat, logLatW) + "  " + auto
}

// logLine is one record as a row: time, command (as the display shortens it,
// made safe to draw), ✓/✗, items, latency or "refused", and the auto mark.
func logLine(r executor.Record, cmdW int, th theme.Theme) string {
	st, items, lat, auto := th.Text("✓"), "-", msg.Latency(r.Latency), ""
	if !r.OK() {
		st = th.Text("✗")
	}
	if r.OK() && r.Items > 0 {
		items = strconv.Itoa(r.Items)
	}
	if r.Refused() {
		lat = msg.Refused
	}
	if r.Auto {
		auto = msg.Auto
	}
	return logCols(r.Time.Format("15:04:05"), layout.EscapeName(r.Display()), st, items, lat, auto, cmdW, logStWidth(th))
}
