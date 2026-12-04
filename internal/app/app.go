// Package app is the root Bubble Tea model: frame layout, key handling and
// the Redis calls it starts as tea.Cmds (Update never blocks).
package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
)

// Fallback size used until the terminal reports one (TERM unset or dumb).
const (
	defaultWidth  = 80
	defaultHeight = 24
)

var (
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	hintStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	cmdStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
)

// Clock is the model's only view of time: Now for stamps, Tick to schedule a
// message (tea.Tick in production).
type Clock interface {
	Now() time.Time
	Tick(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) Tick(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
	return tea.Tick(d, fn)
}

// Options are the session facts the root model displays.
type Options struct {
	Addr string
	DB   int // database selected at start; the model tracks later `:db` switches

	// Clock is the source of time and ticks. Nil uses the real one; tests pass
	// their own so no test waits on real time.
	Clock Clock

	// NoColor is NO_COLOR, read once by main: the view behind an overlay is
	// then left undimmed.
	NoColor bool
}

// Model is the root model.
type Model struct {
	exec      executor.Executor
	opts      Options
	w, h      int
	last      *executor.Record // last recorded command, nil before the first reply
	hdr       headerState      // header values, refresh pause and flash queue (header.go)
	keys      keys.Model       // the keys list, drawn as the frame's body
	db        int              // selected database, shown in the header and the top border
	selecting bool             // a `:db` SELECT is in flight (command.go)
	cmd       Prompt           // the `:` prompt (command.go); while open it takes the hint bar's line
	flt       Prompt           // the `/` filter prompt; it has its own history and shares the hint bar's line
	nav       navStack         // the navigation stack: the keys list, then the open key (nav.go)
	over      *overlayState    // the open overlay (the help modal), nil when none (help.go)
	lg        logState         // the command log's hide-auto choice and selection (log.go)
	val       valueState       // what the value pane shows of the open key (value.go)
}

// New builds the root model around an executor.
func New(exec executor.Executor, opts Options) Model {
	if opts.Clock == nil {
		opts.Clock = realClock{}
	}
	m := Model{exec: exec, opts: opts, w: defaultWidth, h: defaultHeight, hdr: newHeaderState(), keys: keys.New(exec), db: opts.DB, cmd: NewPrompt(":"), flt: NewPrompt("/"), nav: newNav()}
	return m.resize(defaultWidth, defaultHeight)
}

// resize sets the window size and gives the keys list the bordered body.
func (m Model) resize(w, h int) Model {
	m.w, m.h = w, h
	lay := m.layout()
	m.keys = m.keys.Resize(lay.keysW, lay.bodyH)
	if m.val.win != nil && m.val.rowsW != lay.valueW {
		m.val = m.val.rewrap(lay.valueW) // the width changed: wrap again, once
	}
	return m.fitOverlay()
}

// pingedMsg is the PING reply; the command bar reads the executor, not the msg.
type pingedMsg struct{ ok bool }

func (m Model) ping() tea.Cmd {
	return func() tea.Msg {
		res := m.exec.Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
		return pingedMsg{ok: res.Err == nil}
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.ping(), m.refresh(), m.nextRefresh())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m2, cmd := m.update(msg)
	return m2.syncBar().fitOverlay(), cmd
}

// syncBar points the command bar at the executor's last user-caused command,
// whichever message just arrived: one path for every Redis call.
func (m Model) syncBar() Model {
	if r, ok := m.exec.LastUser(); ok {
		m.last = &r
	}
	return m
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	if m2, cmd, ok := m.updateHeader(msg); ok {
		return m2, cmd
	}
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resize(msg.Width, msg.Height), nil
	case pingedMsg:
		if msg.ok { // the connection works: load the keys
			m.keys, cmd = m.keys.Start()
		}
		return m, cmd
	case flash.Message:
		return m.Flash(msg.Level, msg.Text)
	case selectedMsg:
		return m.selected(msg)
	case valueOpenedMsg:
		return m.opened(msg)
	case valueMoreMsg:
		return m.moved(msg)
	case tea.KeyPressMsg:
		switch {
		case msg.String() == "ctrl+c": // the one key outside the keymap: it quits in every state
			m.keys.Stop()
			return m, tea.Quit
		case m.over != nil: // an overlay's handler owns every other key
			return m.over.content.Key(m, msg)
		case m.cmd.Active(): // the prompt owns every other key while it is open
			return m.promptKey(msg)
		case m.flt.Active():
			return m.filterKey(msg)
		}
		if a, ok := keymap.Match(m.nav.top().view, m.keyCtx(), msg.String()); ok {
			return m.act(a)
		}
		return m, nil
	}
	m.keys, cmd = m.keys.Update(msg) // pages and the rest are the keys list's
	return m, cmd
}

// act does what a key press asked for. The keymap decided which action the
// key is in the current view; the views never see key names.
func (m Model) act(a keymap.Action) (Model, tea.Cmd) {
	switch a {
	case keymap.Command:
		m.cmd = m.cmd.Open()
	case keymap.Help:
		return m.showOverlay(helpContent{}), nil
	case keymap.ShowLog:
		return m.showLog(), nil
	case keymap.Filter:
		m.flt = m.flt.OpenWith(m.keys.Filter())
	case keymap.Open:
		return m.open()
	case keymap.Back:
		m.nav = m.nav.pop()
		m = m.closeValue()
	case keymap.ScrollDown, keymap.ScrollUp, keymap.ScrollTop, keymap.ScrollBottom, keymap.CycleFormat, keymap.ValueMore:
		return m.valueAct(a)
	default: // the keys list's own actions
		var cmd tea.Cmd
		m.keys, cmd = m.keys.Act(a)
		return m, cmd
	}
	return m, nil
}

func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m Model) render() string {
	hdr := m.headerView()
	// The two lines after the frame are the bars that barRows counts.
	parts := []string{m.frame(m.layoutUnder(hdr)), " " + m.hintBar(), " " + cmdStyle.Render(m.commandBar())}
	if hdr != "" {
		parts = append([]string{hdr}, parts...)
	}
	screen := strings.Join(parts, "\n")
	if m.over != nil {
		screen = m.over.box.Render(screen, !m.opts.NoColor)
	}
	return screen
}

// hintBar is the line above the command bar: the open prompt, or the hints.
// The hints come from the keymap, as the help modal's rows do (HELP-2).
func (m Model) hintBar() string {
	if m.cmd.Active() {
		return m.cmd.View()
	}
	if m.flt.Active() {
		return m.flt.View()
	}
	return hintStyle.Render(keymap.HintLine(m.nav.top().view, m.keyCtx(), max(1, m.w-1)))
}

func (m Model) commandBar() string {
	if m.last == nil {
		return ""
	}
	r := m.last
	if r.Refused() {
		return fmt.Sprintf("%s   ✗ refused: %s", keys.EscapeName(r.Display()), keys.EscapeName(r.Err()))
	}
	if !r.OK() {
		return fmt.Sprintf("%s   ✗ %s  %s", keys.EscapeName(r.Display()), keys.EscapeName(r.Err()), latency(r.Latency))
	}
	noun := "items"
	if r.Items == 1 {
		noun = "item"
	}
	return fmt.Sprintf("%s   ✓ %d %s  %s", keys.EscapeName(r.Display()), r.Items, noun, latency(r.Latency))
}

func latency(d time.Duration) string {
	if d >= time.Second {
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
	return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
}
