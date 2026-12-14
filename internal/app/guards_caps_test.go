package app_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/testkit"
)

// hashDBWithString has the one string of stringDB and the one hash of hashDB,
// so a test can size-check either kind of read.
func hashDBWithString() *db {
	return &db{
		Names:  []string{"k", "user:1042"},
		Values: map[string]string{"k": "hello"},
		Hashes: map[string][]testkit.Field{"user:1042": {{Name: "name", Value: "ada"}}},
		TTLs:   map[string]int64{"k": 3412, "user:1042": 7200},
	}
}

// CAP-1 x RAW-8: COMMAND INFO is refused. The guard falls back to its built-in
// write table (a write still asks, a read is still bounded), and the lookup is
// not repeated for every command: the registry skips it once denied.
func TestCAP1_DeniedCommandInfoFallsBackToTheBuiltInTable(t *testing.T) {
	m, f := startGuard(t, stringDB("hello"), false)
	denied(f, "COMMAND", "NOPERM this user has no permissions to run the 'command|info' command")
	m = rawRun(t, m, "NEWCMD a") // not in the built-in table: asks the server, which refuses
	m = press(t, m, "esc")
	m = rawRun(t, m, "OTHERCMD b") // the registry knows: no second lookup
	m = press(t, m, "esc")
	infos := 0
	for _, r := range f.Records() {
		if strings.HasPrefix(r.Display(), "COMMAND INFO") {
			infos++
		}
	}
	if infos != 1 {
		t.Errorf("COMMAND INFO was sent %d times, want once", infos)
	}
	n := len(f.Records())
	m = rawRun(t, m, "SET a b")
	if !strings.Contains(screen(m), "Confirm write") || len(userSent(f, n)) != 0 {
		t.Errorf("SET must still ask first:\n%s", screen(m))
	}
	m = press(t, m, "n")
	n = len(f.Records())
	rawRun(t, m, "GET k")
	if got := userSent(f, n); !slices.Equal(got, []string{"GETRANGE k 0 65535"}) {
		t.Errorf("GET sent %v, want the bounded read", got)
	}
	for _, r := range f.Records() {
		if r.Display() == "NEWCMD a" || r.Display() == "OTHERCMD b" {
			if r.Sent() {
				t.Errorf("%s was sent as if it were a read", r.Display())
			}
		}
	}
}

// CAP-1 x guard size check: a size command the server refuses REFUSES the read,
// in words; the unbounded form is never sent, and once the feature is known
// unavailable the check is not even tried.
func TestCAP1_DeniedSizeCommandRefusesTheRawRead(t *testing.T) {
	for _, tc := range []struct {
		name, line, size string
	}{
		{"string", "GET k", "STRLEN"},
		{"hash", "HGETALL user:1042", "HLEN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f := startGuard(t, hashDBWithString(), false)
			denied(f, tc.size, "NOPERM this user has no permissions to run the '"+strings.ToLower(tc.size)+"' command")
			n := len(f.Records())
			m = rawRun(t, m, tc.line)
			want := "size check not available on this instance; " + tc.size + " refused"
			if out := flat(m); !strings.Contains(out, want) {
				t.Errorf("pane lacks %q:\n%s", want, screen(m))
			}
			if got := userSent(f, n); len(got) != 0 {
				t.Errorf("sent %v after a refused size check", got)
			}
			for _, c := range guardSentAfter(f, n) {
				if strings.HasPrefix(c, "GET ") || strings.HasPrefix(c, "HGETALL") || strings.HasPrefix(c, "GETRANGE") || strings.Contains(c, "SCAN") {
					t.Errorf("a read went out after the refused check: %s", c)
				}
			}
			// The registry knows now: the next read is refused without the check.
			m = press(t, m, "esc")
			n = len(f.Records())
			m = rawRun(t, m, tc.line)
			for _, c := range guardSentAfter(f, n) {
				if strings.HasPrefix(c, tc.size) {
					t.Errorf("%s was sent again: %v", tc.size, guardSentAfter(f, n))
				}
			}
			if out := flat(m); !strings.Contains(out, want) {
				t.Errorf("second read: pane lacks %q:\n%s", want, screen(m))
			}
		})
	}
}

// The command the user typed is not tardis's own; the size check and the
// COMMAND INFO lookup made for it are. A refused size check marks the size
// feature (the value pane then shows `size ?`), a refused typed command marks
// nothing.
func TestCAP1_ASizeCheckMadeForARawReadCounts(t *testing.T) {
	m, f := startGuard(t, stringDB("hello"), false)
	denied(f, "STRLEN", "ERR unknown command 'STRLEN'")
	rawRun(t, m, "GET k")
	m = press(t, m, "esc", "enter")
	if top, _ := borders(m); !strings.Contains(top, "size ?") {
		t.Errorf("title = %q: the refused size check did not reach the registry", top)
	}
}
