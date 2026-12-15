package app

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/msg"
)

// Backoff between reconnect probes: 1 s, 2 s, 4 s ... capped at 30 s (NFR-17).
const (
	retryFirst = time.Second
	retryMax   = 30 * time.Second
)

// backoff is the wait before probe number attempt (0 is the first).
func backoff(attempt int) time.Duration {
	return min(retryFirst<<min(attempt, 5), retryMax) // the shift is bounded: 1<<5 s is already over the cap
}

type (
	retryTickMsg struct{}
	probedMsg    struct{ ok bool }
)

// linkState is what the model knows of the connection. The executor records
// every failure (Executor.FaultsSince); the model reads them after each message.
type linkState struct {
	seen     uint64 // newest fault record handled
	lost     bool   // a network error happened and no PING has worked since
	attempt  int    // probes sent in this loss
	needKeys bool   // the first PING failed, so the keys were never loaded
}

// syncFaults turns the executor's new fault records into UI state: a flash for
// a timeout, and for a lost connection a flash, a stale header and one retry
// loop. go-redis redials by itself on the next command; the loop is the PING
// probe that tells the user when it is back.
func (m Model) syncFaults() (Model, tea.Cmd) {
	recs := m.exec.FaultsSince(m.link.seen)
	if len(recs) == 0 {
		return m, nil
	}
	m.link.seen = recs[len(recs)-1].Seq
	var cmds []tea.Cmd
	add := func(c tea.Cmd) { cmds = append(cmds, c) }
	type said struct {
		pipe  int
		fault executor.Fault
	}
	done := map[said]bool{}
	for _, r := range recs {
		// The commands of one pipeline or transaction fail together: say it once.
		if k := (said{r.Pipeline, r.Fault()}); r.Pipeline != 0 {
			if done[k] {
				continue
			}
			done[k] = true
		}
		switch r.Fault() {
		case executor.FaultNetwork:
			wasLost := m.link.lost
			m.link.lost = true
			m.hdr.state.Stale = true
			if wasLost {
				if m.hdr.flash.Len() == 0 { // a read failed while lost: say so again
					m, _ = m.pushMsg(msg.ConnectionLost())
				}
				continue
			}
			m.link.attempt = 0
			var c tea.Cmd
			m, c = m.pushMsg(msg.ConnectionLost())
			add(c)
			add(m.nextRetry())
		case executor.FaultTimeout:
			if m.link.lost { // the probe or a read timing out is part of the loss
				continue
			}
			var c tea.Cmd
			m, c = m.pushMsg(msg.TimedOut(r.Display(), executor.DefaultTimeout))
			add(c)
		}
	}
	return m, tea.Batch(cmds...)
}

// pushMsg queues f without Show's filter.
func (m Model) pushMsg(f flash.Message) (Model, tea.Cmd) { return m.push(f.Level, f.Text) }

func (m Model) nextRetry() tea.Cmd {
	d := backoff(m.link.attempt)
	return m.opts.Clock.Tick(d, func(time.Time) tea.Msg { return retryTickMsg{} })
}

// probe is the PING of a retry (Auto: the user did not send it).
func (m Model) probe() tea.Cmd {
	return func() tea.Msg {
		res := m.exec.Do(context.Background(), executor.Cmd{Args: []any{"PING"}, Auto: true})
		return probedMsg{ok: res.Err == nil}
	}
}

// probed ends the loss on a good PING, or schedules the next probe.
func (m Model) probed(p probedMsg) (Model, tea.Cmd) {
	if !p.ok {
		m.link.attempt++
		return m, m.nextRetry()
	}
	m.link.lost, m.link.attempt = false, 0
	m.hdr.state.Stale = false         // the refresh below sets it again if INFO still fails
	m.hdr.flash = m.hdr.flash.Clear() // "connection lost" is over: "reconnected" replaces it, it does not queue behind it; cleared through the same push path below, so the latch is recomputed there and the consumed Seq stands
	m, fl := m.pushMsg(msg.Reconnected())
	cmds := []tea.Cmd{fl, m.refresh()}
	if m.link.needKeys || m.keys.Failed() {
		m.link.needKeys = false
		var c tea.Cmd
		m.keys, c = m.keys.Restart()
		cmds = append(cmds, c)
	}
	return m, tea.Batch(cmds...)
}
