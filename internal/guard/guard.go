// Package guard decides what the `:` prompt may do with a raw command (RAW-5,
// ADR-0003). Classify is pure: it reads the words of the command and the
// COMMAND INFO answers the caller has collected so far (Guard.Info), and says
// what must happen next. When it needs an answer it has not got, it says so
// (NeedInfo) and the caller asks the server and calls Classify again; the
// caller never has to know a command by name.
package guard

import (
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/msg"
)

// Kind is what the caller must do with the command.
type Kind int

const (
	// Allow: send Args.
	Allow Kind = iota
	// Refuse: send nothing; show Reason, then Hint when there is one.
	Refuse
	// ConfirmWrite: show Args in the confirmation dialog (RAW-6), send them on y.
	ConfirmWrite
	// TypeBack: ask for TypeBack to be typed, then send Args (FLUSHDB, FLUSHALL).
	TypeBack
	// SizeCheck: run Check, then send Args if the value is small, or offer the
	// paged view if it is not.
	SizeCheck
	// NeedInfo: run COMMAND INFO for Lookup, store its answer in Guard.Info, and
	// classify again.
	NeedInfo
)

// Verdict is Classify's answer.
type Verdict struct {
	Kind Kind
	// Args is the command tardis sends, name first: the typed one, or its
	// rewritten, bounded form. Set for every kind but Refuse and NeedInfo.
	Args []string
	// Changed: Args differ from what was typed, so the user is shown both.
	Changed bool

	Reason string // Refuse: why, in the user's words
	Hint   string // Refuse: what to do instead, may be empty

	TypeBack string // TypeBack: the text to type
	Check    *Check // SizeCheck
	Lookup   string // NeedInfo: the lower-case command name for COMMAND INFO
}

// Check is a size check: the commands that measure the value, and how big it
// may be before it is paged.
type Check struct {
	Key string // the key the check is about
	// Field is the hash field of an HGET or HMGET; empty for the whole key.
	Field string
	// Cmds are the size commands (STRLEN, HLEN, ...). Their answers are added up.
	Cmds  [][]string
	Limit int64  // the largest size that is read in place
	Unit  string // what the size counts: bytes, fields, members, items, entries
}

// Guard is what the classifier needs to know about the session.
type Guard struct {
	DB       int  // the selected database (FLUSHDB's type-back text is db<N>)
	ReadOnly bool // read-only mode (RAW-7)
	// Info holds the COMMAND INFO answers so far, by lower-case command name.
	// A name that is missing makes Classify ask for it.
	Info map[string]Info
}

func refuse(reason string) Verdict { return Verdict{Kind: Refuse, Reason: reason} }

func send(k Kind, typed, args []string) Verdict {
	return Verdict{Kind: k, Args: args, Changed: !equal(typed, args)}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Classify judges a command (name first, then arguments).
func (g Guard) Classify(args []string) Verdict {
	if len(args) == 0 {
		return refuse(msg.RawAdmin)
	}
	name := strings.ToUpper(args[0])
	if v, ok := g.refused(name, args); ok {
		return v
	}
	switch name {
	case "DEL":
		out := append([]string{"UNLINK"}, args[1:]...) // DEL frees the values in the server's thread
		return g.write(send(ConfirmWrite, args, out))
	case "FLUSHDB":
		v := send(TypeBack, args, args)
		v.TypeBack = "db" + strconv.Itoa(g.DB)
		return g.write(v)
	case "FLUSHALL":
		v := send(TypeBack, args, args)
		v.TypeBack = "all"
		return g.write(v)
	}
	if v, ok := sized(name, args); ok {
		return v
	}
	if v, ok := bounded(name, args); ok {
		return v
	}
	w, v := g.isWrite(name, args)
	switch {
	case v.Kind == NeedInfo:
		return v
	case w:
		return g.write(send(ConfirmWrite, args, args))
	}
	return send(Allow, args, args)
}

// write turns a write verdict into the read-only refusal when the mode says so.
func (g Guard) write(v Verdict) Verdict {
	if g.ReadOnly {
		return refuse(msg.RawReadOnly)
	}
	return v
}
