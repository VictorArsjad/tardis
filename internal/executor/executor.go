// Package executor is the only path from tardis to Redis. Every call produces
// a Record; the command bar and (later) the command log read those records.
package executor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/VictorArsjad/tardis/internal/layout"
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
	// Confirmed marks a FLUSHDB or FLUSHALL the user confirmed by typing the
	// database name (or "all") back (RAW-5). It is the one thing the NFR-10
	// check exempts, and only for those two commands.
	Confirmed bool
	// Raw marks a command the user typed at the `:` prompt, including a
	// bounded rewrite sent instead of the typed words. A refusal of it says
	// nothing about what tardis itself needs, so it is never recorded as
	// denied (Record.Denied): `:SCAN 0` refused must not end the session.
	// Helper calls made for a raw command (COMMAND INFO, a size check) are
	// Auto instead, and their refusals do count.
	Raw bool
}

// Reply is what Redis answered (or what a Fake is scripted to answer).
type Reply struct {
	Value any
	Err   error
}

// Status is what became of a command: it was sent and Redis accepted it, it
// was sent and failed, or tardis refused to send it (Refuse).
type Status int

const (
	StatusOK Status = iota
	StatusError
	StatusRefused
)

// Record is one line of the command history. Its state is unexported: only the
// recorder can make one, so a refused record cannot be forged by hand.
type Record struct {
	Time   time.Time
	args   []string // password redacted, arguments whole: Full and Display derive from it
	status Status
	err    string
	fault  Fault // what the failure means for the UI (Classify)
	denied bool  // Redis replied that it does not serve the command (Denied)
	// Seq numbers the records of one executor 1, 2, 3, ...: it only grows and
	// stays with the record when the ring drops the older ones, so a screen can
	// find its selected record again.
	Seq uint64
	// Items is the reply's item count.
	Items int
	// Latency is the call's latency. Every record of a pipeline carries the
	// pipeline's total latency (one round trip), so a log must not sum them.
	Latency time.Duration
	Auto    bool
	// Confirmed: the command was sent with Cmd.Confirmed (see there).
	Confirmed bool
	// Pipeline is shared by the records of one pipeline (one round trip);
	// 0 means the command was sent alone.
	Pipeline int
}

// Status is the outcome: OK, error or refused.
func (r Record) Status() Status { return r.status }

// OK reports that the command was sent and Redis accepted it.
func (r Record) OK() bool { return r.status == StatusOK }

// Sent reports that the command reached Redis. A refused command did not.
func (r Record) Sent() bool { return r.status != StatusRefused }

// Refused reports that tardis refused to send the command (Refuse).
func (r Record) Refused() bool { return r.status == StatusRefused }

// Fault is what a failed call means for the UI: a timeout or a network error
// (FaultNone for success and for an error Redis replied with).
func (r Record) Fault() Fault { return r.fault }

// Denied reports that Redis answered that it does not serve the command: an
// unknown command, no permission, a disabled command (CAP-1). A refused record
// is not: tardis never sent it.
func (r Record) Denied() bool { return r.denied }

// Err is Redis's error text, or for a refused command the reason; empty when OK.
func (r Record) Err() string { return r.err }

// Full is the whole command, password redacted, for copying (CMD-5).
func (r Record) Full() string { return strings.Join(r.args, " ") }

// Quoted is the command in the form redis-cli reads back, for copying: an
// argument that is empty, or has a space, quote, backslash, control character
// or byte that is not valid UTF-8 is put in double quotes with redis-cli's
// escapes (\" \\ \n \r \t \a \b, and \xNN for the other bytes). Full is the
// plain join, which Forbidden parses again; Quoted is for people.
func (r Record) Quoted() string { return Quote(r.args) }

// Quote is Record.Quoted for any arguments.
func Quote(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = quoteArg(a)
	}
	return strings.Join(parts, " ")
}

func quoteArg(a string) string {
	plain := a != ""
	for _, c := range a {
		if c == ' ' || c == '"' || c == '\'' || c == '\\' || !unicode.IsPrint(c) || c == utf8.RuneError {
			plain = false
		}
	}
	if plain {
		return a
	}
	return layout.Quote(a)
}

// Display is the command shortened for screens: every argument longer than
// 128 bytes is cut (on a rune boundary) and ends in an ellipsis (CMD-4).
func (r Record) Display() string {
	parts := make([]string, len(r.args))
	for i, a := range r.args {
		if len(a) > maxArgDisplay {
			a = layout.CutBytes(a, maxArgDisplay) + "…"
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
	// Tx sends cmds between MULTI and EXEC, so no other client's command runs
	// between them, and returns one Result per command (not for MULTI or EXEC).
	// It is not a rollback: if a command fails when EXEC runs, the others
	// still take effect, and the failed one's Result carries the error.
	//
	// The log shows what went over the wire: MULTI, each command, EXEC, all
	// of one pipeline id. MULTI and EXEC are Auto (they frame the user's
	// commands, they are not one of them), so the command bar keeps showing
	// the last real command and "hide auto" in the log hides the framing.
	Tx(ctx context.Context, cmds []Cmd) []Result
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
	// FaultsSince is the records newer than seq (Record.Seq) whose Fault is not
	// FaultNone, oldest first: the UI reads it after every message to flash a
	// timeout and to notice a lost connection (NFR-15, NFR-17). It keeps the
	// most recent few only.
	FaultsSince(seq uint64) []Record
	// DeniedSince is the records newer than seq that Redis answered with an
	// unknown-command, NOPERM or disabled-command error (Record.Denied),
	// oldest first: the capability registry reads it after every message (CAP-1).
	DeniedSince(seq uint64) []Record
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
	seq    uint64
	faults []Record // the newest maxFaults records with a Fault
	// denied is the newest maxFaults denied records. The app reads it after
	// every message, so it holds what happened since the last one; a single
	// pipeline of more denied replies than that (a page of TYPEs) keeps its last
	// 64, which still name the feature, and that is all the registry needs.
	denied []Record
	now    func() time.Time // nil: time.Now; tests stamp records with their own
}

// FaultsSince returns the fault records newer than seq.
func (r *recorder) FaultsSince(seq uint64) []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Record
	for _, f := range r.faults {
		if f.Seq > seq {
			out = append(out, f)
		}
	}
	return out
}

// DeniedSince returns the denied records newer than seq.
func (r *recorder) DeniedSince(seq uint64) []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Record
	for _, d := range r.denied {
		if d.Seq > seq {
			out = append(out, d)
		}
	}
	return out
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

// session reads the secret and the clock together, so a record is stamped and
// redacted from one consistent state.
func (r *recorder) session() (secret string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now != nil {
		return r.secret, r.now()
	}
	return r.secret, time.Now()
}

func (r *recorder) recordIn(pipe int, c Cmd, rep Reply, latency time.Duration) Result {
	secret, now := r.session()
	rec := Record{
		Time:     now,
		args:     redact(c.Args, secret),
		Pipeline: pipe,
		Items:    countItems(rep.Value),
		Latency:  latency,
		Auto:     c.Auto,

		Confirmed: c.Confirmed,
	}
	if rep.Err != nil {
		rec.status, rec.err = StatusError, mask(rep.Err.Error(), secret)
		rec.fault = Classify(rep.Err)
		rec.denied = !c.Raw && Denied(rep.Err)
	}
	return Result{Reply: rep, Record: r.store(rec)}
}

// recordTx records a transaction: MULTI, the commands and EXEC, in one pipeline.
// EXEC's reply is the list of the commands' replies.
func (r *recorder) recordTx(cmds []Cmd, reps []Reply, latency time.Duration) []Result {
	id := r.nextPipeline()
	r.recordIn(id, Cmd{Args: []any{"MULTI"}, Auto: true}, Reply{Value: "OK"}, latency)
	out := make([]Result, len(cmds))
	vals := make([]any, len(cmds))
	for i, c := range cmds {
		out[i] = r.recordIn(id, c, reps[i], latency)
		vals[i] = reps[i].Value
	}
	r.recordIn(id, Cmd{Args: []any{"EXEC"}, Auto: true}, Reply{Value: vals}, latency)
	return out
}

// Refuse records c as not sent (see Executor.Refuse).
func (r *recorder) Refuse(c Cmd, reason string) Record {
	secret, now := r.session()
	return r.store(Record{
		Time:   now,
		args:   redact(c.Args, secret),
		status: StatusRefused,
		err:    mask(reason, secret),
		Auto:   c.Auto,
	})
}

// store numbers rec, puts it in the ring and, when the user caused it, in the
// command bar's slot. It returns the record as stored.
func (r *recorder) store(rec Record) Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	rec.Seq = r.seq
	if !rec.Auto {
		r.user, r.hasUsr = rec, true
	}
	if rec.fault != FaultNone {
		r.faults = append(r.faults, rec)
		if len(r.faults) > maxFaults {
			r.faults = r.faults[len(r.faults)-maxFaults:]
		}
	}
	if rec.denied {
		r.denied = append(r.denied, rec)
		if len(r.denied) > maxFaults {
			r.denied = r.denied[len(r.denied)-maxFaults:]
		}
	}
	if len(r.recs) < HistoryCap {
		r.recs = append(r.recs, rec)
	} else {
		r.recs[r.next] = rec
		r.next = (r.next + 1) % HistoryCap
	}
	return rec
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

// Redacts reports whether Record would hide part of the command because it
// carries a credential (AUTH's password, ACL SETUSER's rules, a secret CONFIG
// SET value, ...). The `:` prompt keeps such a line out of its history. It
// knows the credential rules only, not the session password, which only the
// executor holds.
func Redacts(args []string) bool {
	in := make([]any, len(args))
	for i, a := range args {
		in[i] = a
	}
	return !slices.Equal(redact(in, ""), args)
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
	case "HELLO": // HELLO [protover [AUTH user pass] [SETNAME name]]: walk the options from the first argument (a protover is skipped as any other word), so a SETNAME value that reads AUTH is a value
		for i := 1; i < len(parts); {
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

// RedactArgs is args with every credential argument hidden (see redact), for a
// dialog that shows a command before it is sent. The command sent is not changed.
func RedactArgs(args []string) []string {
	in := make([]any, len(args))
	for i, a := range args {
		in[i] = a
	}
	return redact(in, "")
}
