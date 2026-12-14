// Package caps is the registry of what the server will not serve (CAP-1). A
// feature of tardis (a header field, the key count, a shortcut) is available
// until the first reply to one of its commands says the instance does not
// serve it: an unknown command, no ACL permission, a disabled command
// (executor.Denied). From then on it is unavailable for the rest of the
// session. The registry never flips back: an ACL changed meanwhile is picked up
// by restarting tardis.
//
// One place decides: the app hands every record the executor marked denied to
// Observe, and the dependent views read Available / Reasons. Nothing else
// decides, and a network fault or a refusal by tardis never counts, because
// the executor does not mark those records denied.
package caps

import (
	"strings"
	"sync"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// Feature is something tardis needs from the server, named by what it is for.
// The string is also the keymap's Binding.Cap and the key of Reasons.
type Feature string

// The features. Several commands can serve one (Size is six of them).
const (
	Info        Feature = "info"         // INFO: the header's server, role, memory, clients
	DBSize      Feature = "dbsize"       // DBSIZE: the header's key count
	Scan        Feature = "scan"         // SCAN: the key list; without it tardis cannot browse
	Type        Feature = "type"         // TYPE: the list's TYPE column, and what a key opens as
	TTL         Feature = "ttl"          // TTL: the list's TTL column
	Exists      Feature = "exists"       // EXISTS: the exact-name pin of the filter
	Size        Feature = "size"         // STRLEN, HLEN, LLEN, SCARD, ZCARD, XLEN: the size in the value title
	CommandDocs Feature = "command-docs" // COMMAND DOCS: the names Tab completes
	CommandInfo Feature = "command-info" // COMMAND INFO: write detection of a raw command
	Unlink      Feature = "unlink"       // d on a key
	Expire      Feature = "expire"       // t
	Persist     Feature = "persist"      // p
	RenameNX    Feature = "renamenx"     // r
	Rename      Feature = "rename"       // r, after the name proved taken
	Set         Feature = "set"          // e on a string, a new string key
	HSet        Feature = "hset"         // hash: e, a
	HDel        Feature = "hdel"         // hash: d
	LSet        Feature = "lset"         // list: e, d
	LRem        Feature = "lrem"         // list: d
	RPush       Feature = "rpush"        // list: a
	SAdd        Feature = "sadd"         // set: a, e
	SRem        Feature = "srem"         // set: d, e
	ZAdd        Feature = "zadd"         // zset: a, e
	ZRem        Feature = "zrem"         // zset: d
)

// All is every feature, for tests that check a name is one.
func All() []Feature {
	return []Feature{Info, DBSize, Scan, Type, TTL, Exists, Size, CommandDocs, CommandInfo, Unlink, Expire, Persist,
		RenameNX, Rename, Set, HSet, HDel, LSet, LRem, RPush, SAdd, SRem, ZAdd, ZRem}
}

// commands maps a command name (upper case) to the feature it serves. COMMAND
// is by subcommand, see FeatureOf.
var commands = map[string]Feature{
	"INFO": Info, "DBSIZE": DBSize, "SCAN": Scan, "TYPE": Type, "TTL": TTL, "EXISTS": Exists,
	"STRLEN": Size, "HLEN": Size, "LLEN": Size, "SCARD": Size, "ZCARD": Size, "XLEN": Size,
	"UNLINK": Unlink, "EXPIRE": Expire, "PERSIST": Persist, "RENAMENX": RenameNX, "RENAME": Rename,
	"SET": Set, "HSET": HSet, "HDEL": HDel, "LSET": LSet, "LREM": LRem, "RPUSH": RPush,
	"SADD": SAdd, "SREM": SRem, "ZADD": ZAdd, "ZREM": ZRem,
}

// FeatureOf is the feature a command (name first, then arguments) serves, and
// the name to show for it: "STRLEN", "COMMAND DOCS". ok is false for a command
// tardis has no feature for (a raw MEMORY USAGE is the user's own business).
func FeatureOf(args []string) (f Feature, name string, ok bool) {
	if len(args) == 0 {
		return "", "", false
	}
	name = strings.ToUpper(args[0])
	if name == "COMMAND" {
		if len(args) < 2 {
			return "", "", false
		}
		switch sub := strings.ToUpper(args[1]); sub {
		case "DOCS":
			return CommandDocs, name + " " + sub, true
		case "INFO":
			return CommandInfo, name + " " + sub, true
		}
		return "", "", false
	}
	f, ok = commands[name]
	return f, name, ok
}

// MaxReason is the most runes a reason keeps.
const MaxReason = 72

// Shorten makes a server error text fit one line of a flash or a help row: the
// echo of the arguments ("with args beginning with ...") is cut, blanks
// collapse, control characters are escaped, and it ends in an ellipsis past
// MaxReason runes.
func Shorten(s string) string {
	if i := strings.Index(s, ", with args"); i >= 0 {
		s = s[:i]
	}
	s = layout.EscapeName(strings.Join(strings.Fields(s), " "))
	if r := []rune(s); len(r) > MaxReason {
		s = string(r[:MaxReason-1]) + "…"
	}
	return s
}

// Event is a feature that has just become unavailable.
type Event struct {
	Feature Feature
	Command string // the command whose reply said so, for the flash
	Reason  string // the server's error text, shortened
	Seq     uint64 // the record that caused it: only its own failure is covered by the flash
}

// Registry holds which features are unavailable. It is safe for concurrent
// use: the keys list and the value reads ask it from their own goroutines.
type Registry struct {
	mu   sync.RWMutex
	down map[Feature]string
}

// New returns a registry with every feature available.
func New() *Registry { return &Registry{down: map[Feature]string{}} }

// Observe looks at a record. When it is a denied reply to a command of a
// feature that was still available, the feature becomes unavailable and the
// event is returned with first true; every other record changes nothing.
func (r *Registry) Observe(rec executor.Record) (ev Event, first bool) {
	if r == nil || !rec.Denied() {
		return Event{}, false
	}
	f, name, ok := FeatureOf(strings.Fields(rec.Full()))
	if !ok {
		return Event{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, down := r.down[f]; down {
		return Event{}, false
	}
	reason := Shorten(rec.Err())
	r.down[f] = reason
	return Event{Feature: f, Command: name, Reason: reason, Seq: rec.Seq}, true
}

// Available reports that f has not been refused in this session.
func (r *Registry) Available(f Feature) bool {
	if r == nil { // no registry: nothing was refused
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, down := r.down[f]
	return !down
}

// Reason is why f is unavailable; empty while it is available.
func (r *Registry) Reason(f Feature) string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.down[f]
}

// Reasons is a copy of the unavailable features and their reasons, the shape
// keymap.Ctx.Caps takes.
func (r *Registry) Reasons() map[string]string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string, len(r.down))
	for f, why := range r.down {
		out[string(f)] = why
	}
	return out
}
