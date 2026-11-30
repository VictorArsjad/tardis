// Package executor is the only path from tardis to Redis. Every call produces
// a Record; the command bar and (later) the command log read those records.
package executor

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// DefaultTimeout bounds every call that has no earlier deadline.
const DefaultTimeout = 5 * time.Second

// maxArgDisplay is the longest argument shown in a Record before shortening.
const maxArgDisplay = 40

// Cmd is one Redis command. Auto marks background calls (header refresh etc.)
// as opposed to calls the user caused.
type Cmd struct {
	Args []any
	Auto bool
}

// Reply is what Redis answered (or what a Fake is scripted to answer).
type Reply struct {
	Value any
	Err   error
}

// Record is one line of the command history.
type Record struct {
	Time    time.Time
	Display string // password redacted, long arguments shortened
	OK      bool
	Err     string
	Items   int
	Latency time.Duration
	Auto    bool
}

// Result is a Reply plus the Record the call produced.
type Result struct {
	Reply
	Record Record
}

// Executor runs commands and records them. Implementations are safe for
// concurrent use.
type Executor interface {
	Do(ctx context.Context, c Cmd) Result
	Pipeline(ctx context.Context, cmds []Cmd) []Result
	Records() []Record
}

// recorder is shared by every implementation so they record identically.
type recorder struct {
	mu     sync.Mutex
	recs   []Record
	secret string
}

// SetSecret registers the session password. From then on it is replaced by
// *** in every Record's Display and Err (NFR-12, CMD-6), whichever command or
// server message carried it.
func (r *recorder) SetSecret(s string) {
	r.mu.Lock()
	r.secret = s
	r.mu.Unlock()
}

func (r *recorder) record(c Cmd, rep Reply, latency time.Duration) Result {
	r.mu.Lock()
	secret := r.secret
	r.mu.Unlock()
	rec := Record{
		Time:    time.Now(),
		Display: display(c.Args, secret),
		OK:      rep.Err == nil,
		Items:   countItems(rep.Value),
		Latency: latency,
		Auto:    c.Auto,
	}
	if rep.Err != nil {
		rec.Err = mask(rep.Err.Error(), secret)
	}
	r.mu.Lock()
	r.recs = append(r.recs, rec)
	r.mu.Unlock()
	return Result{Reply: rep, Record: rec}
}

// mask replaces the session secret in s by ***.
func mask(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "***")
}

// Records returns a copy of the history, oldest first.
func (r *recorder) Records() []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Record(nil), r.recs...)
}

func countItems(v any) int {
	switch x := v.(type) {
	case nil:
		return 0
	case []any:
		return len(x)
	case map[any]any:
		return len(x)
	case map[string]any:
		return len(x)
	default:
		return 1
	}
}

// display renders args for humans: AUTH secrets are hidden and any argument
// longer than maxArgDisplay is cut.
func display(args []any, secret string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		s := mask(fmt.Sprint(a), secret)
		if r := []rune(s); len(r) > maxArgDisplay {
			s = string(r[:maxArgDisplay]) + "…"
		}
		parts[i] = s
	}
	if len(parts) > 0 && strings.EqualFold(parts[0], "AUTH") {
		for i := 1; i < len(parts); i++ {
			parts[i] = "***"
		}
	}
	return strings.Join(parts, " ")
}
