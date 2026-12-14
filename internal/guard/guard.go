// Package guard decides what the `:` prompt may do with a raw command. Today
// it is the stopgap of ticket 18: an allowlist of read-only, non-blocking
// commands whose transfer is bounded by what the user names, and a refusal for
// everything else. Ticket 19 replaces the body of Classify with the ADR-0003
// classifier and adds Kinds (rewrite, confirm, type-back, size check) with
// their payloads to Verdict; callers keep building a Guard and calling Classify.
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
	// Refuse: send nothing; show Reason.
	Refuse
)

// Verdict is Classify's answer.
type Verdict struct {
	Kind   Kind
	Reason string // Refuse: why, in the user's words
}

// Guard is what the classifier needs to know about the session. Ticket 19
// adds the COMMAND INFO flags table (RAW-8) next to these.
type Guard struct {
	DB       int  // the selected database (FLUSHDB's type-back text is db<N>)
	ReadOnly bool // read-only mode (RAW-7)
}

func refuse(reason string) Verdict { return Verdict{Kind: Refuse, Reason: reason} }

// Classify judges a command (name first, then arguments).
func (g Guard) Classify(args []string) Verdict {
	if len(args) == 0 {
		return refuse(msg.RawNotYet)
	}
	name := strings.ToUpper(args[0])
	switch {
	case plain[name]:
		return Verdict{Kind: Allow}
	case scanFamily[name]:
		if scanBounded(name, args) {
			return Verdict{Kind: Allow}
		}
		return refuse(msg.RawCountUnbounded)
	case name == "GETRANGE":
		if len(args) == 4 && boundedRange(args[2], args[3]) {
			return Verdict{Kind: Allow}
		}
		return refuse(msg.RawRangeUnbounded)
	}
	if forms, ok := withSub[name]; ok && len(args) > 1 {
		if f, ok := forms[strings.ToUpper(args[1])]; ok && f.fits(len(args)) {
			return Verdict{Kind: Allow}
		}
	}
	return refuse(msg.RawNotYet)
}

// maxRange is the widest GETRANGE the stopgap allows, in bytes (one value page).
const maxRange = 64 << 10

func boundedRange(start, end string) bool {
	s, err1 := strconv.ParseInt(start, 10, 64)
	e, err2 := strconv.ParseInt(end, 10, 64)
	return err1 == nil && err2 == nil && s >= 0 && e >= s && e-s < maxRange
}

// maxScanCount is the largest COUNT a SCAN-family call may ask for. Redis
// walks COUNT buckets in one blocking call and its default is 10.
const maxScanCount = 1000

// scanFamily are the cursor commands: SCAN cursor, and HSCAN/SSCAN/ZSCAN key cursor.
var scanFamily = map[string]bool{"SCAN": true, "HSCAN": true, "SSCAN": true, "ZSCAN": true}

// scanBounded reports that a SCAN-family call has its cursor, and that every
// COUNT in it is a whole number from 1 to maxScanCount. COUNT absent is fine.
func scanBounded(name string, args []string) bool {
	i := 2 // SCAN cursor [options]
	if name != "SCAN" {
		i = 3 // XSCAN key cursor [options]
	}
	if len(args) < i {
		return false
	}
	for ; i < len(args); i++ {
		switch strings.ToUpper(args[i]) {
		case "MATCH", "TYPE": // their value is a pattern or a type name, never an option
			i++
		case "COUNT":
			i++
			if i >= len(args) {
				return false
			}
			if n, err := strconv.ParseInt(args[i], 10, 64); err != nil || n < 1 || n > maxScanCount {
				return false
			}
		}
	}
	return true
}

// plain are the commands allowed with any arguments: read-only, never
// blocking, and bounded by the values the user names (keys, one cursor): their
// reply does not grow with the data.
var plain = set("PING", "ECHO", "TYPE", "TTL", "PTTL", "EXISTS", "STRLEN", "HLEN", "LLEN", "SCARD",
	"ZCARD", "XLEN", "DBSIZE", "INFO", "TIME", "HEXISTS", "SISMEMBER", "ZSCORE", "ZRANK")

// form is the number of words (the name included) a command + subcommand
// takes: exactly n, or at least n when open (the words are names the user lists).
type form struct {
	n    int
	open bool
}

func (f form) fits(words int) bool { return words == f.n || f.open && words > f.n }

// withSub are the allowed commands named by command and subcommand. The forms
// are exact: MEMORY USAGE k SAMPLES 0 walks the whole value, so it is refused.
// COMMAND DOCS and INFO take the names the user lists; bare, they list every
// command.
var withSub = map[string]map[string]form{
	"OBJECT":  {"ENCODING": {3, false}, "FREQ": {3, false}, "IDLETIME": {3, false}},
	"MEMORY":  {"USAGE": {3, false}},
	"COMMAND": {"DOCS": {3, true}, "INFO": {3, true}, "COUNT": {2, false}},
	"CLIENT":  {"GETNAME": {2, false}, "ID": {2, false}},
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}
