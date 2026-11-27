// Package testkit holds helpers shared by every test package: the suite-wide
// forbidden-command trace check, the integration-server env lookup and golden
// file comparison.
package testkit

import (
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// TB is the subset of testing.TB the helpers use, so they can be tested.
type TB interface {
	Helper()
	Cleanup(func())
	Errorf(format string, args ...any)
	Skipf(format string, args ...any)
	Fatalf(format string, args ...any)
}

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

// forbidden reports whether a recorded command line is one NFR-10 forbids.
// Only the leading words are read, which the recorder never shortens.
func forbidden(display string) bool {
	words := strings.Fields(strings.ToUpper(display))
	if len(words) == 0 {
		return false
	}
	if forbiddenAlone[words[0]] {
		return true
	}
	return len(words) > 1 && forbiddenSub[words[0]][words[1]]
}

// ForbiddenSent returns the display of every recorded command that NFR-10 forbids.
func ForbiddenSent(ex executor.Executor) []string {
	var out []string
	for _, r := range ex.Records() {
		if forbidden(r.Display) {
			out = append(out, r.Display)
		}
	}
	return out
}

// Guard fails the test at cleanup if ex was ever sent a forbidden command.
// Call it right after creating an executor in any test.
func Guard(t TB, ex executor.Executor) {
	t.Helper()
	t.Cleanup(func() {
		for _, v := range ForbiddenSent(ex) {
			t.Errorf("forbidden command sent (NFR-10): %s", v)
		}
	})
}
