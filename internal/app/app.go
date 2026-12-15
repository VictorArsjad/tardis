// Package app is the root Bubble Tea model: frame layout, key handling and
// the Redis calls it starts as tea.Cmds (Update never blocks).
package app

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/theme"
)

// Fallback size used until the terminal reports one (TERM unset or dumb).
const (
	defaultWidth  = 80
	defaultHeight = 24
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

	// Theme is decided once by main (theme.Detect): colour, ASCII borders and
	// glyphs. The zero value is the full look. Without colour the view behind
	// an overlay is left undimmed.
	Theme theme.Theme

	// ReadOnly is read-only mode (READ-4). Ticket 20 sets it from --readonly;
	// the raw prompt's guard already refuses writes when it is on (RAW-7).
	ReadOnly bool

	// Minimal starts in minimal mode (MIN-7): an explicit choice, set from
	// --minimal by main, that wins over the automatic height choice.
	Minimal bool
}

// Model is the root model.
type Model struct {
	exec executor.Executor
	opts Options
	sty  theme.Styles // the styles of opts.Theme
	w, h int
	// modeChoice is the explicit layout-mode choice (MIN-7): --minimal at
	// start, then z. Views never read it; they get minimal() through the
	// screen layout.
	modeChoice layoutChoice
	last       *executor.Record // last recorded command, nil before the first reply
	hdr        headerState      // header values, refresh pause and flash queue (header.go)
	keys       keys.Model       // the keys list, drawn as the frame's body
	db         int              // selected database, shown in the header and the top border
	selecting  bool             // a `:db` SELECT is in flight (command.go)
	cmd        Prompt           // the `:` prompt (command.go); while open it takes the hint bar's line
	flt        Prompt           // the `/` filter prompt; it has its own history and shares the hint bar's line
	writing    bool             // a confirmed write is in flight: set at y, cleared when its reply is handled (confirm.go)
	ask        askState         // the `t` and `r` input (write.go); it shares the hint bar's line too
	nav        navStack         // the navigation stack: the keys list, then the open key (nav.go)
	over       *overlayState    // the open overlay (the help modal), nil when none (help.go)
	lg         logState         // the command log's hide-auto choice and selection (log.go)
	val        valueState       // what the value pane shows of the open key (value.go)
	raw        rawState         // the raw command pane's exchanges and Tab names (raw.go)
	link       linkState        // the connection: timeouts, loss and the retry loop (resilience.go)
	cap        capState         // the commands the server refused (caps.go)
}

// New builds the root model around an executor.
func New(exec executor.Executor, opts Options) Model {
	if opts.Clock == nil {
		opts.Clock = realClock{}
	}
	sty := opts.Theme.Styles()
	reg := caps.New()
	m := Model{exec: exec, opts: opts, sty: sty, w: defaultWidth, h: defaultHeight, hdr: newHeaderState(), keys: keys.New(exec).WithStyles(sty).WithCaps(reg), db: opts.DB, cmd: NewPrompt(":"), flt: NewPrompt("/"), nav: newNav(), cap: capState{reg: reg}}
	if opts.Minimal {
		m.modeChoice = choiceMinimal
	}
	return m.resize(defaultWidth, defaultHeight)
}

// resize sets the window size and gives the keys list the body the current
// layout (full or minimal) calls for.
func (m Model) resize(w, h int) Model {
	m.w, m.h = w, h
	lay := m.layout()
	m.keys = m.keys.WithMinimal(lay.minimal).Resize(lay.keysW, lay.bodyH)
	if m.val.win != nil && m.val.shown.width() != lay.valueW {
		m.val.shown = m.val.shown.resize(lay.valueW) // the width changed: wrap again, once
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

func (m Model) Update(ev tea.Msg) (tea.Model, tea.Cmd) {
	m2, cmd := m.update(ev)
	m2, fc := m2.syncBar().syncFaults()
	m2, cc := m2.syncCaps()
	// One relayout after every message (resize also fits the overlay): the
	// body height can change without a WindowSizeMsg in minimal mode, when
	// a prompt opens or closes, a flash comes or goes (MIN-3, MIN-9), or z
	// flips the mode; the list and pane must be sized for the frame that
	// will draw. In full mode this is the same layout every time.
	return m2.resize(m2.w, m2.h), tea.Batch(cmd, fc, cc)
}

// syncBar points the command bar at the executor's last user-caused command,
// whichever message just arrived: one path for every Redis call.
func (m Model) syncBar() Model {
	if r, ok := m.exec.LastUser(); ok {
		m.last = &r
	}
	return m
}

func (m Model) update(in tea.Msg) (Model, tea.Cmd) {
	if m2, cmd, ok := m.updateHeader(in); ok {
		return m2, cmd
	}
	if _, key := in.(tea.KeyPressMsg); key && m.cap.scan != "" { // CAP-5: the error screen, any key exits
		m.keys.Stop()
		return m, tea.Quit
	}
	var cmd tea.Cmd
	switch ev := in.(type) {
	case tea.WindowSizeMsg:
		return m.resize(ev.Width, ev.Height), nil
	case retryTickMsg:
		return m, m.probe()
	case probedMsg:
		return m.probed(ev)
	case pingedMsg:
		if ev.ok { // the connection works: load the keys
			m.keys, cmd = m.keys.Start()
		} else {
			m.link.needKeys = true // the first load never ran: do it on reconnect
		}
		return m, cmd
	case flash.Message:
		return m.Show(ev)
	case selectedMsg:
		return m.selected(ev)
	case valueOpenedMsg:
		return m.opened(ev)
	case valueMoreMsg:
		return m.moved(ev)
	case wroteMsg:
		return m.wrote(ev)
	case itemCheckedMsg:
		return m.itemChecked(ev)
	case ttlReadMsg:
		return m.ttlRead(ev)
	case renamedMsg:
		return m.renameRead(ev)
	case tea.PasteMsg:
		if m.over != nil { // only the editor takes pasted text
			if p, ok := m.over.content.(pasteTaker); ok {
				return p.Paste(m, ev.Content)
			}
		}
		return m, nil
	case rawRepliedMsg:
		return m.rawReplied(ev)
	case rawInfoMsg:
		return m.rawInfoRead(ev)
	case rawSizedMsg:
		return m.rawSized(ev)
	case namesMsg:
		return m.namesLoaded(ev)
	case tea.KeyPressMsg:
		switch {
		case ev.String() == "ctrl+c": // the one key outside the keymap: it quits in every state
			m.keys.Stop()
			return m, tea.Quit
		case m.cmd.Active(): // the prompt owns every other key while it is open, over the raw pane too
			return m.promptKey(ev)
		case m.over != nil: // an overlay's handler owns every other key
			return m.over.content.Key(m, ev)
		case m.ask.Active():
			return m.askKey(ev)
		case m.flt.Active():
			return m.filterKey(ev)
		}
		if a, ok := keymap.Match(m.nav.top().view, m.keyCtx(), ev.String()); ok {
			return m.act(a)
		}
		if m2, c, ok := m.blockedKey(ev.String()); ok { // its command is refused here (CAP-4)
			return m2, c
		}
		return m, nil
	}
	m.keys, cmd = m.keys.Update(in) // pages and the rest are the keys list's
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
	case keymap.ToggleMinimal: // z (MIN-7, MIN-8): flip the explicit choice; redraw only, send nothing
		if m.minimal() {
			m.modeChoice = choiceFull
		} else {
			m.modeChoice = choiceMinimal
		}
		return m.resize(m.w, m.h), nil
	case keymap.Filter:
		m.flt = m.flt.OpenWith(m.keys.Filter())
	case keymap.Open:
		return m.open()
	case keymap.Back:
		m.nav = m.nav.pop()
		m = m.closeValue()
	case keymap.ReadOnlyBlocked: // a write key in read-only mode (READ-1)
		return m.Show(msg.ReadOnlyBlocked())
	case keymap.Delete, keymap.SetTTL, keymap.Persist, keymap.Rename, keymap.CopyKey:
		return m.keyAction(a)
	case keymap.EditValue, keymap.AddElem, keymap.DeleteElem:
		return m.editAct(a)
	case keymap.AddKey:
		return m.addKey()
	case keymap.ScrollDown, keymap.ScrollUp, keymap.ScrollTop, keymap.ScrollBottom, keymap.CycleFormat, keymap.ValueMore, keymap.ToggleOrder:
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
	if m.cap.scan != "" {
		return m.opts.Theme.Finish(m.failureScreen())
	}
	minimal := m.minimal() // computed once for this render (S2)
	hdr := m.headerView(minimal)
	lay := m.layoutUnder(hdr, minimal)
	var parts []string
	if hdr != "" {
		parts = append(parts, hdr)
	}
	parts = append(parts, m.frame(lay))
	if lay.minimal {
		// No hint bar and no command bar by default (MIN-3, MIN-4): a
		// prompt takes the bottom line while open, and the command bar
		// appears only while a qualifying flash shows (bottomRows counts
		// exactly these lines).
		if p, ok := m.promptLine(); ok {
			parts = append(parts, " "+p)
		}
		if m.showCmdBar(lay) {
			parts = append(parts, " "+m.sty.Cmd.Render(m.opts.Theme.Text(m.commandBar())))
		}
	} else {
		// The two lines after the frame are the bars that barRows counts.
		parts = append(parts, " "+m.hintBar(), " "+m.sty.Cmd.Render(m.opts.Theme.Text(m.commandBar())))
	}
	screen := strings.Join(parts, "\n")
	if m.over != nil {
		screen = m.over.box.Render(screen, !m.opts.Theme.NoColor)
	}
	return m.opts.Theme.Finish(screen)
}

// promptLine is the open prompt's line (`t`/`r` ask, `:`, `/`), in that
// order, and whether one is open. It is the same line in both modes
// (MIN-9): in full mode it replaces the hint bar's line, in minimal mode
// it takes the bottom line.
func (m Model) promptLine() (string, bool) {
	switch {
	case m.ask.Active():
		return m.ask.View(), true
	case m.cmd.Active():
		return m.cmd.View(), true
	case m.flt.Active():
		return m.flt.View(), true
	}
	return "", false
}

// promptActive reports whether a prompt owns the bottom line.
func (m Model) promptActive() bool { _, ok := m.promptLine(); return ok }

// hintBar is the line above the command bar: the open prompt, or the hints.
// The hints come from the keymap, as the help modal's rows do (HELP-2).
func (m Model) hintBar() string {
	if p, ok := m.promptLine(); ok {
		return p
	}
	return m.sty.Hint.Render(keymap.HintLine(m.nav.top().view, m.keyCtx(), max(1, m.w-1)))
}

// showCmdBar is MIN-3's command bar rule for minimal mode: it shows only
// while the front flash entry carries the qualifier latched at its own
// push (a write or an error caused it; see headerState.barConsumed and
// flash.Queue.FrontBar), and goes when that entry expires. lay carries
// the mode computed once for this layout (S2).
func (m Model) showCmdBar(lay screenLayout) bool {
	return lay.minimal && m.hdr.flash.FrontBar()
}

func (m Model) commandBar() string {
	if m.last == nil {
		return ""
	}
	r := m.last
	switch {
	case r.Refused():
		return msg.CmdRefused(r.Display(), r.Err())
	case !r.OK():
		return msg.CmdFailed(r.Display(), r.Err(), r.Latency)
	}
	return msg.CmdOK(r.Display(), r.Items, r.Latency)
}
