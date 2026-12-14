package app

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/header"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
)

// refreshEvery is the header refresh period (HEAD-2). It is a tea.Tick that
// is re-armed when the previous refresh ends, so refreshes never overlap and
// there is no goroutine loop.
const refreshEvery = 5 * time.Second

type (
	refreshTickMsg time.Time
	flashTickMsg   time.Time
	refreshedMsg   struct {
		info, dbsize *executor.Result // nil: not asked, the server does not serve it (CAP-3)
		db           int              // the database selected when the refresh started
	}
)

type headerState struct {
	state  header.State
	flash  flash.Queue
	dialog bool // an overlay is open; set only by showOverlay (help.go)
}

func newHeaderState() headerState { return headerState{} }

// dialogOpen reports whether a dialog or overlay is showing; the header does
// not refresh while one is (HEAD-2). showOverlay sets the flag.
func (m Model) dialogOpen() bool { return m.hdr.dialog }

// refresh sends INFO and DBSIZE as auto commands in one pipeline, leaving out
// the one the server refused (CAP-3): it is not asked again, and when both are
// refused nothing is sent. The reply carries the database it was started
// under: after a `:db` a reply that comes late describes the wrong database
// and is dropped.
func (m Model) refresh() tea.Cmd {
	db := m.db
	var cmds []executor.Cmd
	wantInfo, wantSize := m.cap.reg.Available(caps.Info), m.cap.reg.Available(caps.DBSize)
	if wantInfo {
		cmds = append(cmds, executor.Cmd{Args: []any{"INFO"}, Auto: true})
	}
	if wantSize {
		cmds = append(cmds, executor.Cmd{Args: []any{"DBSIZE"}, Auto: true})
	}
	if len(cmds) == 0 {
		return nil
	}
	return func() tea.Msg {
		rs := m.exec.Pipeline(context.Background(), cmds)
		out := refreshedMsg{db: db}
		if wantInfo {
			out.info, rs = &rs[0], rs[1:]
		}
		if wantSize {
			out.dbsize = &rs[0]
		}
		return out
	}
}

func (m Model) nextRefresh() tea.Cmd {
	return m.opts.Clock.Tick(refreshEvery, func(t time.Time) tea.Msg { return refreshTickMsg(t) })
}

// Show returns the model with f queued for the frame's top border. It is the
// only way in: the messages come from package msg, which fixes their level.
func (m Model) Show(f flash.Message) (Model, tea.Cmd) { return m.push(f.Level, f.Text) }

// showFailure flashes what make says about err, unless err is a timeout or a
// lost connection: the fault loop (syncFaults) already says that, once, from
// the executor's record. The decision is on the error, never on flash text.
func (m Model) showFailure(err error, make func(error) flash.Message) (Model, tea.Cmd) {
	if executor.Classify(err) != executor.FaultNone {
		return m, nil
	}
	return m.Show(make(err))
}

// push returns the model with a message queued for the frame's top border
// (HELP-5). The command is the repaint tick, and only when the queue was empty:
// while it is not, a tick chain is already running and re-arms itself on
// flashTickMsg.
func (m Model) push(l flash.Level, text string) (Model, tea.Cmd) {
	wasEmpty := m.hdr.flash.Len() == 0
	m.hdr.flash = m.hdr.flash.Push(m.opts.Clock.Now(), l, text)
	if !wasEmpty {
		return m, nil
	}
	return m, m.flashRepaint()
}

// flashRepaint ticks at the front message's deadline, if there is one.
func (m Model) flashRepaint() tea.Cmd {
	end, ok := m.hdr.flash.Deadline()
	if !ok {
		return nil
	}
	return m.opts.Clock.Tick(end.Sub(m.opts.Clock.Now()), func(t time.Time) tea.Msg { return flashTickMsg(t) })
}

// updateHeader handles the header's own messages; ok is false for any other.
func (m Model) updateHeader(in tea.Msg) (Model, tea.Cmd, bool) {
	switch ev := in.(type) {
	case refreshTickMsg:
		if m.dialogOpen() || m.link.lost { // while lost the retry probe is the only traffic
			return m, m.nextRefresh(), true
		}
		// The next tick is armed here and nowhere else, so the one chain is
		// never doubled by a refresh started for another reason (`:db`). A
		// refresh is bounded by the executor timeout, below the period, so
		// refreshes do not overlap.
		return m, tea.Batch(m.refresh(), m.nextRefresh()), true
	case refreshedMsg:
		if ev.db != m.db {
			return m, nil, true
		}
		var err error
		m.hdr.state, err = m.hdr.state.ApplyParts(ev.info, ev.dbsize)
		var cmds []tea.Cmd
		if err != nil {
			var c tea.Cmd
			m, c = m.showFailure(err, msg.RefreshFailed)
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...), true
	case flashTickMsg:
		m.hdr.flash = m.hdr.flash.Expire(m.opts.Clock.Now())
		return m, m.flashRepaint(), true
	default:
		return m, nil, false
	}
}

// flashStyle is how a flash is drawn: its style and its icon.
type flashStyle struct {
	style lipgloss.Style
	icon  string
}

// flashIcons are the flash icons by level, Unicode and ASCII.
var flashIcons = map[flash.Level][2]string{
	flash.Info:  {"ℹ", "i"},
	flash.Warn:  {"⚠", "!"},
	flash.Error: {"✗", "x"},
}

// flashLook is how a flash of level l is drawn.
func (m Model) flashLook(l flash.Level) flashStyle {
	icon := flashIcons[l][0]
	if m.opts.Theme.ASCII {
		icon = flashIcons[l][1]
	}
	st := m.sty.FlashInfo
	switch l {
	case flash.Warn:
		st = m.sty.FlashWarn
	case flash.Error:
		st = m.sty.FlashError
	}
	return flashStyle{st, icon}
}

const (
	// fullHeaderRows is the screen height from which the header has its full layout.
	fullHeaderRows = 24
	headerGap      = 3 // columns between the left block and the right column
)

// headerView is the header as screen lines joined by newlines (empty: no
// header). It is the one place the header layout is chosen, and render sizes
// the body from what it returns. It only reads the model: flash expiry happens
// in Update. The flash is not here: it is in the frame's top border (see
// topBorder). The (stale) mark is built here only, and stays on screen: the
// header text is cut to leave room for it (HEAD-3). The 3-line layout cuts its
// first column only, so the values stay visible.
// lockMark is the header's padlock in read-only mode (READ-3, HEAD-4): the
// emoji in Unicode, [RO] where the terminal cannot render it (ASCII mode).
// It follows db<N> on the Server line; the header package places it before
// the columns are joined, so its cell width cannot misalign them.
func (m Model) lockMark() string {
	if !m.opts.ReadOnly {
		return ""
	}
	if m.opts.Theme.ASCII {
		return " [RO]"
	}
	return " 🔒"
}

func (m Model) headerView() string {
	var mark string
	if m.hdr.state.Stale {
		mark = m.sty.Stale.Render("(stale)")
	}
	lock := m.lockMark()
	if m.h < fullHeaderRows {
		// Fallback: one line on a short terminal. Until ticket 24 (minimal
		// mode), this fallback keeps the border, so the flash stays in
		// topBorder.
		if mark != "" {
			mark = " " + mark
		}
		line := m.sty.Header.Render(m.hdr.state.View(m.opts.Addr, m.db, lock))
		return ansi.Truncate(line, max(m.w-ansi.StringWidth(mark), 0), "…") + mark
	}
	budget := m.w // columns for the left block
	if mark != "" {
		budget -= headerGap + ansi.StringWidth(mark)
	}
	left := m.hdr.state.Rows(m.opts.Addr, m.db, budget, lock)
	for i, row := range left {
		// Rows cannot cut its second column; this holds on a very narrow screen.
		left[i] = m.sty.Header.Render(ansi.Truncate(row, budget, "…"))
	}
	right := make([]string, len(left))
	right[len(right)-1] = mark
	return strings.Join(layout.JoinBlocks(left, right, m.w, headerGap), "\n")
}

// lineCount is the number of screen lines in s; an empty string has none.
func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}
