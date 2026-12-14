// Package flash is the queue of short messages shown in the title of the
// frame's top border (HELP-5). It holds no clock: callers pass the time in, so
// tests and later tickets control it.
package flash

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// Level is how serious a message is.
type Level int

const (
	Info Level = iota
	Warn
	Error
)

// Show times (HELP-5): errors stay twice as long as the rest.
const (
	InfoFor  = 3 * time.Second
	ErrorFor = 6 * time.Second
)

// maxQueued bounds the queue so a failing loop cannot grow it without end.
const maxQueued = 8

// Message is one flash.
type Message struct {
	Level Level
	Text  string
}

// For is how long the message stays visible.
func (m Message) For() time.Duration {
	if m.Level == Error {
		return ErrorFor
	}
	return InfoFor
}

type entry struct {
	Message
	shown time.Time // when the message reached the front
	// bar is this entry's own command-bar qualifier (MIN-3, minimal mode),
	// latched by the owner at push time from the record that caused it.
	// It travels with the entry: a queued flash carries its qualifier to
	// the front instead of inheriting whatever is newest then.
	bar bool
}

// Queue shows one message at a time; the others wait their turn. It is a
// plain value: methods return the new queue and never change the receiver, so
// copies of the owning model cannot share state. Only the owner's Update
// replaces its queue (Push/PushBar, Expire, Clear); View code reads with
// Front and FrontBar.
type Queue struct{ q []entry }

// Len is the number of messages waiting or showing.
func (q Queue) Len() int { return len(q.q) }

// Front is the message to show. It is a pure read: it does not look at the
// clock, so a message stays until Expire removes it.
func (q Queue) Front() (Message, bool) {
	if len(q.q) == 0 {
		return Message{}, false
	}
	return q.q[0].Message, true
}

// Deadline is when the front message ends, for scheduling the Expire call.
func (q Queue) Deadline() (time.Time, bool) {
	if len(q.q) == 0 {
		return time.Time{}, false
	}
	return q.q[0].shown.Add(q.q[0].For()), true
}

// FrontBar is whether the front entry carries a command-bar qualifier
// (MIN-3): false when the queue is empty or the front entry has none.
func (q Queue) FrontBar() bool {
	return len(q.q) > 0 && q.q[0].bar
}

// Clear empties the queue. The owner replaces what was showing through its
// usual push path afterwards (the reconnected flash, resilience.go), so
// latch state computed in that push is the only qualifier in force.
func (q Queue) Clear() Queue { return Queue{} }

// Push adds a message without a command-bar qualifier (PushBar with false).
func (q Queue) Push(now time.Time, l Level, text string) Queue {
	return q.PushBar(now, l, text, false)
}

// PushBar adds a message with bar as its command-bar qualifier (MIN-3).
// A flash is one line (HELP-5): escape sequences are
// removed and each run of white space becomes one space. A message equal to the last one queued (same level and
// text) is dropped, so a failure that repeats does not pile up. When the queue
// is full the oldest waiting message is dropped. A message pushed onto an
// empty queue is stamped as shown at now.
func (q Queue) PushBar(now time.Time, l Level, text string, bar bool) Queue {
	text = strings.Join(strings.Fields(ansi.Strip(text)), " ")
	n := len(q.q)
	if n > 0 && q.q[n-1].Message == (Message{l, text}) {
		return q
	}
	out := make([]entry, 0, n+1)
	out = append(out, q.q...)
	if len(out) >= maxQueued {
		out = append(out[:1], out[2:]...) // keep the one on screen
	}
	e := entry{Message: Message{l, text}, bar: bar}
	if len(out) == 0 {
		e.shown = now
	}
	return Queue{append(out, e)}
}

// Expire drops messages whose time is up at now; the next one is stamped as
// shown at now.
func (q Queue) Expire(now time.Time) Queue {
	rest := q.q
	for len(rest) > 0 {
		if rest[0].shown.IsZero() {
			rest = append([]entry(nil), rest...)
			rest[0].shown = now
		}
		if now.Before(rest[0].shown.Add(rest[0].For())) {
			break
		}
		rest = rest[1:]
	}
	return Queue{rest}
}
