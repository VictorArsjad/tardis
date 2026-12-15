package executor

import (
	"fmt"
	"strings"
)

// The forbidden-command rules live here, not in testkit, so that NewFake can
// enforce them without importing testkit (testkit already imports executor).

// forbiddenAlone are commands refused whatever their arguments (PRD RAW-5).
var forbiddenAlone = map[string]bool{
	"KEYS": true, "DEL": true, "FLUSHALL": true, "FLUSHDB": true,
	"DEBUG": true, "SHUTDOWN": true, "MONITOR": true, "SAVE": true,
	"REPLICAOF": true, "SLAVEOF": true,
}

// forbiddenSub are command + subcommand pairs refused (PRD RAW-5): the
// write sides of CONFIG, CLUSTER, ACL and CLIENT.
var forbiddenSub = map[string]map[string]bool{
	"CONFIG": set("SET", "REWRITE", "RESETSTAT"),
	"CLUSTER": set("ADDSLOTS", "ADDSLOTSRANGE", "DELSLOTS", "DELSLOTSRANGE", "FAILOVER", "FLUSHSLOTS",
		"FORGET", "MEET", "REPLICATE", "RESET", "SAVECONFIG", "SET-CONFIG-EPOCH", "SETSLOT"),
	"ACL":    set("SETUSER", "DELUSER", "LOAD", "SAVE"),
	"CLIENT": set("KILL", "PAUSE"),
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// ForbiddenArgs reports whether a command (name first, then arguments) is one
// NFR-10 forbids. Only the name and the subcommand are read.
func ForbiddenArgs(args []any) bool {
	if len(args) == 0 {
		return false
	}
	name := strings.ToUpper(fmt.Sprint(args[0]))
	if forbiddenAlone[name] {
		return true
	}
	return len(args) > 1 && forbiddenSub[name][strings.ToUpper(fmt.Sprint(args[1]))]
}

// Forbidden is ForbiddenArgs for a command line such as a Record's Display.
func Forbidden(line string) bool {
	words := strings.Fields(line)
	args := make([]any, len(words))
	for i, w := range words {
		args[i] = w
	}
	return ForbiddenArgs(args)
}

// ForbiddenIn returns the command line of every record NFR-10 forbids. A
// refused record was never sent, so it is not a violation.
func ForbiddenIn(recs []Record) []string {
	var out []string
	for _, r := range recs {
		if r.Sent() && Forbidden(r.Full()) && !(r.Confirmed && isFlush(r.args)) {
			out = append(out, r.Display())
		}
	}
	return out
}

// isFlush reports FLUSHDB or FLUSHALL: the commands a typed-back name confirms.
func isFlush(args []string) bool {
	if len(args) == 0 {
		return false
	}
	n := strings.ToUpper(args[0])
	return n == "FLUSHDB" || n == "FLUSHALL"
}
