package app

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
)

// capState is what the model knows of the server's missing commands (CAP-1).
// The registry is shared with the keys list and the value reads, which run
// outside Update; only syncCaps writes it.
type capState struct {
	reg  *caps.Registry
	seen uint64 // newest denied record handled
	// scan is why SCAN was refused (CAP-5): the model shows the error screen
	// instead of the UI, and Failure reports it for the exit code.
	scan string
}

// syncCaps turns the executor's new denied records into UI state: each feature
// is marked unavailable once, with one flash (CAP-2). It runs after every
// message, like syncFaults, so no call site decides for itself. A record
// tardis refused (guard) or a network fault is never denied (the recorder does
// not mark it), so neither counts.
func (m Model) syncCaps() (Model, tea.Cmd) {
	recs := m.exec.DeniedSince(m.cap.seen)
	if len(recs) == 0 {
		return m, nil
	}
	m.cap.seen = recs[len(recs)-1].Seq
	var cmds []tea.Cmd
	for _, r := range recs {
		ev, first := m.cap.reg.Observe(r)
		if !first {
			continue
		}
		if ev.Feature == caps.Scan {
			m.cap.scan = ev.Reason
			m.keys.Stop()
			continue
		}
		if msg.Quiet(string(ev.Feature)) {
			continue
		}
		var c tea.Cmd
		m, c = m.pushMsg(msg.Unavailable(string(ev.Feature), ev.Command, ev.Reason))
		cmds = append(cmds, c)
	}
	return m, tea.Batch(cmds...)
}

// covered reports that the capability flash already says why a command of
// this feature failed: the write's own failure flash is left out then, so the
// refusal is flashed once (CAP-2).
func (m Model) covered(rec interface {
	Denied() bool
	Full() string
}) bool {
	if !rec.Denied() {
		return false
	}
	f, _, ok := caps.FeatureOf(strings.Fields(rec.Full()))
	return ok && !msg.Quiet(string(f))
}

// Failure is why tardis cannot go on, nil while it can: main reads it from the
// final model to exit non-zero (CAP-5).
func (m Model) Failure() error {
	if m.cap.scan == "" {
		return nil
	}
	return errors.New(msg.ScanRefusedError(m.cap.scan))
}

// failureScreen is the full screen shown instead of the UI while Failure is set.
func (m Model) failureScreen() string {
	return msg.ScanRefused + "\n\n" + m.cap.scan + "\n\n" + msg.PressAnyKey + "\n"
}

// blockedKey flashes why a shortcut does nothing: its command is refused here.
func (m Model) blockedKey(key string) (Model, tea.Cmd, bool) {
	b, why, ok := keymap.Blocked(m.nav.top().view, m.keyCtx(), key)
	if !ok {
		return m, nil, false
	}
	cmd := strings.ToUpper(b.Cap)
	if cmd == "" { // a key that works on several types: the commands it sends
		cmd = b.Redis
	}
	m, c := m.Show(msg.KeyUnavailable(b.Key, cmd, why))
	return m, c, true
}
