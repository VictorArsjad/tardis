package app

import (
	"fmt"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/overlay"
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

var logSelStyle = lipgloss.NewStyle().Reverse(true)

// logState is what the log remembers: whether auto commands are hidden (kept
// for the session, also when the log is closed) and the selected record.
type logState struct {
	hideAuto bool
	sel      int // index into the executor's records; snapped to a shown one when used
}

func (m Model) logCtx() keymap.Ctx { return keymap.Ctx{HideAuto: m.lg.hideAuto} }

// shown reports whether the log lists r.
func (s logState) shown(r executor.Record) bool { return !(s.hideAuto && r.Auto) }

// snap is sel moved to the nearest listed record: newer ones first, then
// older ones. -1 when none is listed.
func (s logState) snap(recs []executor.Record) int {
	if len(recs) == 0 {
		return -1
	}
	from := min(max(s.sel, 0), len(recs)-1)
	for i := from; i < len(recs); i++ {
		if s.shown(recs[i]) {
			return i
		}
	}
	for i := from - 1; i >= 0; i-- {
		if s.shown(recs[i]) {
			return i
		}
	}
	return -1
}

// step is the listed record next to sel in direction d (+1 newer, -1 older);
// sel itself at the end.
func (s logState) step(recs []executor.Record, sel, d int) int {
	for i := sel + d; i >= 0 && i < len(recs); i += d {
		if s.shown(recs[i]) {
			return i
		}
	}
	return sel
}

// showLog opens the log on the newest command.
func (m Model) showLog() Model {
	m.lg.sel = len(m.exec.Records()) // snapped to the newest listed one
	m = m.showOverlay(overlay.New("", "", nil), logKey)
	m.over.rebuild = logBox
	return m.fitOverlay()
}

// logKey is the log's key handler. The log's keymap table decides what a key
// asks for.
func logKey(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	recs := m.exec.Records()
	sel := m.lg.snap(recs)
	a, _ := keymap.Match(keymap.Log, m.logCtx(), k.String())
	var cmd tea.Cmd
	switch a {
	case keymap.CloseLog:
		return m.closeOverlay(), nil
	case keymap.MoveDown:
		sel = m.lg.step(recs, sel, +1)
	case keymap.MoveUp:
		sel = m.lg.step(recs, sel, -1)
	case keymap.Top:
		sel = m.lg.step(recs, -1, +1)
	case keymap.Bottom:
		sel = m.lg.step(recs, len(recs), -1)
	case keymap.ToggleAuto:
		m.lg.hideAuto = !m.lg.hideAuto
		m.lg.sel = sel
		sel = m.lg.snap(recs)
	case keymap.Copy:
		if sel >= 0 { // OSC52 carries the whole command, password redacted (CMD-5, CMD-6)
			var fl tea.Cmd
			m, fl = m.Flash(flash.Info, "copied")
			cmd = tea.Batch(tea.SetClipboard(recs[sel].Full()), fl)
		}
	}
	if sel >= 0 {
		m.lg.sel = sel
	}
	return m.fitOverlay(), cmd
}

// refreshOverlay re-reads what an overlay shows from the model (the log's
// rows); the help modal has nothing to re-read.
func (m Model) refreshOverlay() Model {
	if m.over != nil && m.over.rebuild != nil {
		return m.fitOverlay()
	}
	return m
}

// logBox builds the log box from the executor's records at the current
// width, and says which content line is the selected one.
func logBox(m Model, prev overlay.Box) (overlay.Box, int) {
	recs := m.exec.Records()
	sel := m.lg.snap(recs)
	inner := max(m.w-6, 1) // the box's border, padding and a margin on both sides
	cmdW := max(inner-logFixed, logMinCmdW)
	var lines []string
	reveal := -1
	for i, r := range recs {
		if !m.lg.shown(r) {
			continue
		}
		line := layout.Fit(logLine(r, cmdW), inner)
		if i == sel {
			reveal, line = len(lines), logSelStyle.Render(line)
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		lines = []string{"(no commands)"}
	}
	title := "Command log (session)"
	if m.lg.hideAuto {
		title += " · auto hidden"
	}
	head := layout.Fit(logCols("TIME", "COMMAND", "ST", "ITEMS", "LATENCY", "", cmdW), inner)
	return prev.WithLines(lines).WithHead(head).Retitle(title, keymap.FooterLine(keymap.Log, m.logCtx())), reveal
}

// logCols lays out one row's columns.
func logCols(tm, cmd, st, items, lat, auto string, cmdW int) string {
	return layout.Fit(tm, logTimeW) + "  " + layout.Fit(cmd, cmdW) + "  " + layout.Fit(st, logStW) + "  " +
		layout.Fit(items, logItemsW) + "  " + layout.Fit(lat, logLatW) + "  " + auto
}

// logLine is one record as a row: time, command (as the display shortens it,
// made safe to draw), ✓/✗, items, latency or "refused", and the auto mark.
func logLine(r executor.Record, cmdW int) string {
	st, items, lat, auto := "✓", "-", latency(r.Latency), ""
	if !r.OK {
		st = "✗"
	}
	if r.OK && r.Items > 0 {
		items = strconv.Itoa(r.Items)
	}
	if r.Refused {
		lat = "refused"
	}
	if r.Auto {
		auto = "auto"
	}
	return logCols(r.Time.Format("15:04:05"), keys.EscapeName(r.Display()), st, items, lat, auto, cmdW)
}

// refusedText is the command bar's reading of a refused command.
func refusedText(r *executor.Record) string {
	return fmt.Sprintf("%s   ✗ refused: %s", r.Display(), r.Err)
}
