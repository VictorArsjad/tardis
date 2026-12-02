// Package executor is the only path from tardis to Redis. Every call produces
// a Record; the command bar and (later) the command log read those records.
package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// DefaultTimeout bounds every call that has no earlier deadline.
const DefaultTimeout = 5 * time.Second

// maxArgDisplay is the longest argument, in bytes, that Record.Display shows
// before shortening it (CMD-4).
const maxArgDisplay = 128

// HistoryCap is how many records the history keeps; the oldest fall off (CMD-4).
const HistoryCap = 5000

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
	Time time.Time
	args []string // password redacted, arguments whole: Full and Display derive from it
	OK   bool
	Err  string
	// Items is the reply's item count.
	Items int
	// Latency is the call's latency. Every record of a pipeline carries the
	// pipeline's total latency (one round trip), so a log must not sum them.
	Latency time.Duration
	Auto    bool
	// Refused marks a command tardis did not send (Refuse): OK is false, Err is
	// the reason, and Items and Latency are zero.
	Refused bool
	// Pipeline is shared by the records of one pipeline (one round trip);
	// 0 means the command was sent alone.
	Pipeline int
}

// Full is the whole command, password redacted, for copying (CMD-5).
func (r Record) Full() string { return strings.Join(r.args, " ") }

// Display is the command shortened for screens: every argument longer than
// 128 bytes is cut (on a rune boundary) and ends in an ellipsis (CMD-4).
func (r Record) Display() string {
	parts := make([]string, len(r.args))
	for i, a := range r.args {
		if len(a) > maxArgDisplay {
			cut := maxArgDisplay
			for cut > 0 && !utf8.RuneStart(a[cut]) {
				cut--
			}
			a = a[:cut] + "…"
		}
		parts[i] = a
	}
	return strings.Join(parts, " ")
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
	// Select switches the database of every later call (not only of one
	// pooled connection) and records SELECT n as a user command. When Redis
	// refuses, the database stays as it was and the Result carries the error.
	Select(ctx context.Context, db int) Result
	Records() []Record
	// Refuse records c as a command tardis refused to send (RAW-5, ticket 19):
	// nothing reaches Redis. The record is a failed one marked Refused, with
	// reason as its Err. It counts as the user's last command, so the command
	// bar shows it (CMD-1), and it stays in the log (CMD-2). Its arguments are
	// redacted like any other (CMD-6): a refused CONFIG SET requirepass must
	// not leak the password.
	Refuse(c Cmd, reason string) Record
	// LastUser is the newest record that is not Auto: the command bar shows it.
	LastUser() (Record, bool)
}

// recorder is shared by every implementation so they record identically.
type recorder struct {
	mu     sync.Mutex
	recs   []Record // ring: grows to HistoryCap, then next overwrites the oldest
	next   int
	secret string
	pipes  int
	user   Record // newest non-Auto record
	hasUsr bool
	now    func() time.Time // nil: time.Now; tests stamp records with their own
}

// LastUser returns the newest record whose command the user caused.
func (r *recorder) LastUser() (Record, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.user, r.hasUsr
}

// nextPipeline returns a fresh pipeline id (never 0).
func (r *recorder) nextPipeline() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pipes++
	return r.pipes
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
	return r.recordIn(0, c, rep, latency)
}

func (r *recorder) recordIn(pipe int, c Cmd, rep Reply, latency time.Duration) Result {
	r.mu.Lock()
	secret := r.secret
	r.mu.Unlock()
	rec := Record{
		Time:     r.stamp(),
		args:     redact(c.Args, secret),
		Pipeline: pipe,
		OK:       rep.Err == nil,
		Items:    countItems(rep.Value),
		Latency:  latency,
		Auto:     c.Auto,
	}
	if rep.Err != nil {
		rec.Err = mask(rep.Err.Error(), secret)
	}
	return r.store(rec, rep)
}

// Refuse records c as not sent (see Executor.Refuse).
func (r *recorder) Refuse(c Cmd, reason string) Record {
	r.mu.Lock()
	secret := r.secret
	r.mu.Unlock()
	rec := Record{
		Time:    r.stamp(),
		args:    redact(c.Args, secret),
		Err:     mask(reason, secret),
		Auto:    c.Auto,
		Refused: true,
	}
	return r.store(rec, Reply{Err: errors.New(rec.Err)}).Record
}

func (r *recorder) stamp() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// store puts rec in the ring and, when the user caused it, in the command bar's slot.
func (r *recorder) store(rec Record, rep Reply) Result {
	r.mu.Lock()
	if !rec.Auto {
		r.user, r.hasUsr = rec, true
	}
	if len(r.recs) < HistoryCap {
		r.recs = append(r.recs, rec)
	} else {
		r.recs[r.next] = rec
		r.next = (r.next + 1) % HistoryCap
	}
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
	return append(append([]Record(nil), r.recs[r.next:]...), r.recs[:r.next]...)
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

// secretConfigs are the CONFIG SET parameters whose value is a secret.
var secretConfigs = map[string]bool{
	"requirepass": true, "masterauth": true, "primaryauth": true,
	"tls-key-file-pass": true, "tls-client-key-file-pass": true,
}

// redact renders args as strings with the session secret masked and every
// credential argument hidden: AUTH's, HELLO ... AUTH user pass, MIGRATE ...
// AUTH pass / AUTH2 user pass, ACL SETUSER's password and hash rules (>pw,
// <pw, #hash, !hash) and the value of the secret CONFIG SET parameters (a
// refused CONFIG SET or ACL SETUSER is still logged).
func redact(args []any, secret string) []string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = mask(fmt.Sprint(a), secret)
	}
	hide := func(from, n int) {
		for i := from; i < from+n && i < len(parts); i++ {
			parts[i] = "***"
		}
	}
	if len(parts) == 0 {
		return parts
	}
	switch strings.ToUpper(parts[0]) {
	case "AUTH":
		hide(1, len(parts))
	case "HELLO": // HELLO [protover [AUTH user pass] [SETNAME name]]: walk the options, so a SETNAME value that reads AUTH is a value
		for i := 2; i < len(parts); {
			switch strings.ToUpper(parts[i]) {
			case "AUTH":
				hide(i+1, 2)
				i += 3
			case "SETNAME":
				i += 2
			default:
				i++
			}
		}
	case "MIGRATE": // MIGRATE host port key db timeout [options] [KEYS k...]: the options start at the sixth argument
		for i := 6; i < len(parts) && !strings.EqualFold(parts[i], "KEYS"); {
			switch strings.ToUpper(parts[i]) {
			case "AUTH":
				hide(i+1, 1)
				i += 2
			case "AUTH2":
				hide(i+1, 2)
				i += 3
			default:
				i++
			}
		}
	case "CONFIG":
		if len(parts) > 2 && strings.EqualFold(parts[1], "SET") {
			for i := 2; i+1 < len(parts); i += 2 {
				if secretConfigs[strings.ToLower(parts[i])] {
					hide(i+1, 1)
				}
			}
		}
	case "ACL":
		if len(parts) > 3 && strings.EqualFold(parts[1], "SETUSER") {
			for i := 3; i < len(parts); i++ {
				if strings.ContainsAny(parts[i][:min(1, len(parts[i]))], "><#!") {
					hide(i, 1)
				}
			}
		}
	}
	return parts
}
