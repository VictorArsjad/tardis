// Package guard decides what the `:` prompt may do with a raw command. Today
// it is the stopgap of ticket 18: an allowlist of read-only, non-blocking,
// bounded commands, and a refusal for everything else. Ticket 19 replaces the
// body of Classify with the ADR-0003 classifier (refuse, rewrite, confirm,
// type-back, size-check); the caller already switches on Verdict.Kind.
package guard

import (
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/msg"
)

// Kind is what the caller must do with the command.
type Kind int

const (
	// Allow: send it as typed.
	Allow Kind = iota
	// Refuse: send nothing; show Reason and, when set, the Hint.
	Refuse
	// The kinds below are the seam for ticket 19. The caller treats each as a
	// refusal until it learns to act on it (see app/raw.go).

	// Rewrite: send Args instead of what was typed (DEL → UNLINK), shown as sent.
	Rewrite
	// ConfirmWrite: send only after the EDIT-1 confirm dialog says yes.
	ConfirmWrite
	// TypeBack: send only after the user types Typed back (FLUSHDB: db0).
	TypeBack
	// SizeCheck: ask the key's size first; over the threshold offer the paged view.
	SizeCheck
)

// Verdict is Classify's answer.
type Verdict struct {
	Kind   Kind
	Reason string   // Refuse: why, in the user's words
	Hint   string   // Refuse: what to do instead, empty for none
	Args   []string // Rewrite: the command to send
	Typed  string   // TypeBack: the text the user must type
}

// Classify judges a command (name first, then arguments).
func Classify(args []string) Verdict {
	if len(args) == 0 {
		return Verdict{Kind: Refuse, Reason: msg.RawNotYet}
	}
	name := strings.ToUpper(args[0])
	if plain[name] {
		return Verdict{Kind: Allow}
	}
	if subs, ok := withSub[name]; ok && len(args) > 1 {
		if min, ok := subs[strings.ToUpper(args[1])]; ok && len(args) >= min {
			return Verdict{Kind: Allow}
		}
	}
	if name == "GETRANGE" && len(args) == 4 {
		if boundedRange(args[2], args[3]) {
			return Verdict{Kind: Allow}
		}
		return Verdict{Kind: Refuse, Reason: msg.RawRangeUnbounded}
	}
	if name == "GETRANGE" {
		return Verdict{Kind: Refuse, Reason: msg.RawRangeUnbounded}
	}
	return Verdict{Kind: Refuse, Reason: msg.RawNotYet}
}

// maxRange is the widest GETRANGE the stopgap allows, in bytes (one value page).
const maxRange = 64 << 10

func boundedRange(start, end string) bool {
	s, err1 := strconv.ParseInt(start, 10, 64)
	e, err2 := strconv.ParseInt(end, 10, 64)
	return err1 == nil && err2 == nil && s >= 0 && e >= s && e-s < maxRange
}

// plain are the commands allowed with any arguments: read-only, never
// blocking, and bounded by what the user names (a key, or SCAN's cursor).
var plain = set("PING", "ECHO", "TYPE", "TTL", "PTTL", "EXISTS", "STRLEN", "HLEN", "LLEN", "SCARD",
	"ZCARD", "XLEN", "DBSIZE", "INFO", "TIME", "HGET", "HMGET", "HEXISTS", "SISMEMBER", "ZSCORE",
	"ZRANK", "LINDEX", "SCAN", "HSCAN", "SSCAN", "ZSCAN")

// withSub are the allowed commands that are named by command and subcommand,
// with the number of words (the name included) the form needs.
var withSub = map[string]map[string]int{
	"OBJECT":  {"ENCODING": 3, "FREQ": 3, "IDLETIME": 3},
	"MEMORY":  {"USAGE": 3},
	"COMMAND": {"DOCS": 3, "INFO": 3, "COUNT": 2}, // bare COMMAND DOCS/INFO list every command
	"CLIENT":  {"GETNAME": 2, "ID": 2},
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}
