package executor

import "strings"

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

// Forbidden reports whether a recorded command line is one NFR-10 forbids.
// Only the leading words are read, which the recorder never shortens.
func Forbidden(display string) bool {
	words := strings.Fields(strings.ToUpper(display))
	if len(words) == 0 {
		return false
	}
	if forbiddenAlone[words[0]] {
		return true
	}
	return len(words) > 1 && forbiddenSub[words[0]][words[1]]
}

// ForbiddenIn returns the display of every record whose command NFR-10 forbids.
func ForbiddenIn(recs []Record) []string {
	var out []string
	for _, r := range recs {
		if Forbidden(r.Display()) {
			out = append(out, r.Display())
		}
	}
	return out
}
