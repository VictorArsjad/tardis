// Package flash is the queue of short messages shown at the right end of the
// header (HELP-5). It holds no clock: callers pass the time in, so tests and
// later tickets control it.
package flash

import "time"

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
	shown time.Time // zero until the message reaches the front
}

// Queue shows one message at a time; the others wait their turn.
type Queue struct{ q []entry }

func New() *Queue { return &Queue{} }

// Len is the number of messages waiting or showing.
func (q *Queue) Len() int { return len(q.q) }

// Push adds a message. A message equal to the last one queued (same level and
// text) is dropped, so a failure that repeats does not pile up. When the queue
// is full the oldest waiting message is dropped.
func (q *Queue) Push(now time.Time, l Level, text string) {
	q.advance(now)
	if n := len(q.q); n > 0 && q.q[n-1].Message == (Message{l, text}) {
		return
	}
	if len(q.q) >= maxQueued {
		q.q = append(q.q[:1], q.q[2:]...) // keep the one on screen
	}
	q.q = append(q.q, entry{Message: Message{l, text}})
	q.advance(now)
}

// Current is the message to show at time now.
func (q *Queue) Current(now time.Time) (Message, bool) {
	q.advance(now)
	if len(q.q) == 0 {
		return Message{}, false
	}
	return q.q[0].Message, true
}

// NextChange says how long from now until the screen text changes, so the
// caller can schedule a repaint.
func (q *Queue) NextChange(now time.Time) (time.Duration, bool) {
	q.advance(now)
	if len(q.q) == 0 {
		return 0, false
	}
	return q.q[0].shown.Add(q.q[0].For()).Sub(now), true
}

// advance drops expired messages and stamps the new front.
func (q *Queue) advance(now time.Time) {
	for len(q.q) > 0 {
		f := &q.q[0]
		if f.shown.IsZero() {
			f.shown = now
		}
		if now.Before(f.shown.Add(f.For())) {
			return
		}
		q.q = q.q[1:]
	}
}
