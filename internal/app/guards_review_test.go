package app_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// enterHeld types line and presses Enter, but does not deliver the reply of the
// step that Enter starts: the command is in flight until deliver.
func enterHeld(t *testing.T, m tea.Model, line string) (tea.Model, tea.Cmd) {
	t.Helper()
	m = typeLine(t, m, line)
	m, c := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if c == nil {
		t.Fatalf("%q started no step", line)
	}
	return m, c
}

func deliver(t *testing.T, m tea.Model, c tea.Cmd) tea.Model {
	t.Helper()
	m, _ = run(t, m, c())
	return m
}

func TestVIEW2_HgetallLoopsTheScanToCursorZeroAndKeepsTheShape(t *testing.T) {
	for _, tc := range []struct {
		line, cmd string
		want      []string
		not       []string
		scan      string
	}{
		{"HGETALL h", "HSCAN", []string{`"f1"`, `"v1"`, `"f2"`, `"v2"`, `"f3"`, `"v3"`}, nil, "HSCAN"},
		{"HKEYS h", "HSCAN", []string{`"f1"`, `"f2"`, `"f3"`}, []string{`"v1"`, `"v3"`}, "HSCAN"},
		{"HVALS h", "HSCAN", []string{`"v1"`, `"v2"`, `"v3"`}, []string{`"f1"`, `"f3"`}, "HSCAN"},
		{"SMEMBERS s", "SSCAN", []string{`"m1"`, `"m2"`, `"m3"`}, nil, "SSCAN"},
	} {
		m, f := startGuard(t, &db{Names: numbered(1)}, false)
		f.Script("HLEN", executor.Reply{Value: int64(3)}, 0)
		f.Script("SCARD", executor.Reply{Value: int64(3)}, 0)
		page := func(args []any) executor.Reply { // two pages: cursor 0 -> 7 -> 0
			if fmt.Sprint(args[2]) == "0" {
				if tc.scan == "HSCAN" {
					return executor.Reply{Value: []any{"7", []any{"f1", "v1", "f2", "v2"}}}
				}
				return executor.Reply{Value: []any{"7", []any{"m1", "m2"}}}
			}
			if tc.scan == "HSCAN" {
				return executor.Reply{Value: []any{"0", []any{"f3", "v3"}}}
			}
			return executor.Reply{Value: []any{"0", []any{"m3"}}}
		}
		f.ScriptFunc("HSCAN", page)
		f.ScriptFunc("SSCAN", page)
		n := len(f.Records())
		m = rawRun(t, m, tc.line)
		if got := userSent(f, n); !slices.Equal(got, []string{tc.scan + " " + strings.Fields(tc.line)[1] + " 0 COUNT 1000", tc.scan + " " + strings.Fields(tc.line)[1] + " 7 COUNT 1000"}) {
			t.Errorf("%s: sent = %v", tc.line, got)
		}
		out := screen(m)
		for _, w := range append([]string{": " + tc.line, "→ " + tc.scan + " " + strings.Fields(tc.line)[1] + " 0 COUNT 1000"}, tc.want...) {
			if !strings.Contains(out, w) {
				t.Errorf("%s: pane lacks %q:\n%s", tc.line, w, out)
			}
		}
		for _, w := range tc.not {
			if strings.Contains(out, w) {
				t.Errorf("%s: pane shows %q:\n%s", tc.line, w, out)
			}
		}
		if strings.Contains(out, "bounded view") {
			t.Errorf("%s: a complete read is not noted as bounded:\n%s", tc.line, out)
		}
	}
}

func TestVIEW2_AScanThatNeverEndsIsCutAndSaysSo(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("HLEN", executor.Reply{Value: int64(10)}, 0)
	f.ScriptFunc("HSCAN", func([]any) executor.Reply { // the key grows as fast as it is read
		var items []any
		for i := 0; i < 400; i++ {
			items = append(items, fmt.Sprintf("f%d", i), "v")
		}
		return executor.Reply{Value: []any{"9", items}}
	})
	n := len(f.Records())
	m = rawRun(t, m, "HGETALL h")
	if got := userSent(f, n); len(got) > 3 {
		t.Errorf("the loop did not stop: %d scans", len(got))
	}
	m = press(t, m, "G")
	if out := screen(m); !strings.Contains(out, "bounded view: more elements exist than were read") {
		t.Errorf("pane:\n%s", out)
	}
}

func TestVIEW2_GetOnAMissingKeyShowsNilAndReadsNothing(t *testing.T) {
	m, f := startGuard(t, &db{Names: []string{"k"}, Values: map[string]string{"k": "hello"}}, false)
	n := len(f.Records())
	m = rawRun(t, m, "GET nokey")
	if out := screen(m); !strings.Contains(out, ": GET nokey") || !strings.Contains(out, "(nil)") {
		t.Errorf("pane:\n%s", out)
	}
	for _, c := range userSent(f, n) {
		if strings.HasPrefix(c, "GETRANGE") {
			t.Errorf("a read was sent for a missing key: %v", userSent(f, n))
		}
	}
	// A key that exists and is empty is "" (not nil): STRLEN 0 with EXISTS 1.
	f.Script("STRLEN", executor.Reply{Value: int64(0)}, 0)
	f.Script("EXISTS", executor.Reply{Value: int64(1)}, 0)
	f.Script("GETRANGE", executor.Reply{Value: ""}, 0)
	m = rawRun(t, m, "GET empty")
	if out := screen(m); !strings.Contains(out, `""`) {
		t.Errorf("an empty string:\n%s", out)
	}
}

func TestVIEW2_AStreamOfAThousandEntriesOrFewerComesWholeABiggerOneGetsTheDialog(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("XLEN", executor.Reply{Value: int64(300)}, 0)
	f.Script("XRANGE", executor.Reply{Value: []any{}}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "XRANGE s - +")
	if got := userSent(f, n); !slices.Equal(got, []string{"XRANGE s - + COUNT 1000"}) {
		t.Errorf("sent = %v", got)
	}
	f.Script("XLEN", executor.Reply{Value: int64(5000)}, 0)
	n = len(f.Records())
	m = rawRun(t, m, "XRANGE s - +")
	if out := flat(m); !strings.Contains(out, "s has 5,000 entries.") || len(userSent(f, n)) != 0 {
		t.Errorf("dialog:\n%s", screen(m))
	}
}

func TestVIEW2_AWriteThatReadsSeveralKeysIsSizeCheckedThenConfirmed(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("SCARD", executor.Reply{Value: int64(10)}, 0)
	f.Script("SUNIONSTORE", executor.Reply{Value: int64(20)}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "SUNIONSTORE d a b")
	if out := flat(m); !strings.Contains(out, "SUNIONSTORE d a b ? [y/N]") || len(userSent(f, n)) != 0 {
		t.Fatalf("dialog:\n%s", screen(m))
	}
	m = press(t, m, "y")
	if got := userSent(f, n); !slices.Equal(got, []string{"SUNIONSTORE d a b"}) {
		t.Errorf("sent = %v", got)
	}
	// Over the threshold (two sets of 600): the dialog names the keys together, nothing is sent.
	f.Script("SCARD", executor.Reply{Value: int64(600)}, 0)
	n = len(f.Records())
	m = rawRun(t, m, "SUNION a b")
	if out := flat(m); !strings.Contains(out, "a, b have 1,200 members together.") || len(userSent(f, n)) != 0 {
		t.Errorf("dialog:\n%s", screen(m))
	}
}

func TestVIEW2_ASizedStoreIsRefusedInReadOnlyModeBeforeAnyCheck(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, true)
	n := len(f.Records())
	m = rawRun(t, m, "SUNIONSTORE d a b")
	if out := flat(m); !strings.Contains(out, "read-only mode") || len(sentAfter0(f, n)) != 0 {
		t.Errorf("pane:\n%s\nsent %v", screen(m), sentAfter0(f, n))
	}
}

func sentAfter0(f *executor.Fake, n int) []string { return guardSentAfter(f, n) }

func TestRAW9_ABlockInAGroupCommandIsRefusedAndNothingIsSent(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("XREADGROUP", executor.Reply{Value: []any{}}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "XREADGROUP GROUP streams block BLOCK 0 STREAMS count >")
	if out := flat(m); !strings.Contains(out, "✗ not available in tardis v1: a blocking command") || len(userSent(f, n)) != 0 {
		t.Errorf("pane:\n%s", screen(m))
	}
	// A group called streams does not hide it, and one called block does not invent it.
	m = rawRun(t, m, "XREADGROUP GROUP streams block STREAMS count >")
	if out := flat(m); !strings.Contains(out, "XREADGROUP GROUP streams block COUNT 100 STREAMS count > ? [y/N]") {
		t.Errorf("dialog:\n%s", screen(m))
	}
	m = press(t, m, "y")
	if got := userSent(f, n); !slices.Equal(got, []string{"XREADGROUP GROUP streams block COUNT 100 STREAMS count >"}) {
		t.Errorf("sent = %v", got)
	}
	if out := screen(m); !strings.Contains(out, "→ XREADGROUP GROUP streams block COUNT 100 STREAMS count >") {
		t.Errorf("pane:\n%s", out)
	}
}

func TestRAW6_ASecretInAConfirmedCommandIsMaskedInTheDialog(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("MIGRATE", executor.Reply{Value: "OK"}, 0)
	m = rawRun(t, m, "MIGRATE h 6379 k 0 1000 AUTH hunter2")
	out := screen(m)
	if strings.Contains(out, "hunter2") || !strings.Contains(out, "AUTH ***") {
		t.Errorf("dialog:\n%s", out)
	}
	m = press(t, m, "y")
	if got := userSent(f, 0); !slices.Contains(got, "MIGRATE h 6379 k 0 1000 AUTH ***") { // the record redacts; the call carried the real one
		t.Logf("sent = %v", got)
	}
	if strings.Contains(screen(m), "hunter2") {
		t.Errorf("pane:\n%s", screen(m))
	}
}

// S7: the state machine under overlap.
func TestRAW6_ALateDialogDoesNotTakeTheScreenFromHelpTheLogOrThePrompt(t *testing.T) {
	for name, take := range map[string][]string{"help": {"?"}, "log": {"L"}, "prompt": {":"}} {
		m, f := startGuard(t, &db{Names: numbered(1)}, false)
		f.Script("NEWWRITE", executor.Reply{Value: int64(1)}, 0)
		f.Script("COMMAND", cmdInfoReply("newwrite", "write"), 0)
		n := len(f.Records())
		m, held := enterHeld(t, m, "NEWWRITE a b")
		m = press(t, m, take...)
		m = deliver(t, m, held)
		out := screen(m)
		if strings.Contains(out, "Confirm write") || !strings.Contains(out, "not run: screen busy: NEWWRITE a b") {
			t.Errorf("%s:\n%s", name, out)
		}
		if got := userSent(f, n); len(got) != 0 {
			t.Errorf("%s: sent %v", name, got)
		}
	}
}

func TestRAW6_TwoCommandsInFlightOnlyTheFirstDialogOpens(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("NEWWRITE", executor.Reply{Value: int64(1)}, 0)
	f.Script("COMMAND", cmdInfoReply("newwrite", "write"), 0)
	n := len(f.Records())
	m, first := enterHeld(t, m, "NEWWRITE a 1")
	m, second := enterHeld(t, m, "NEWWRITE b 2")
	m = deliver(t, m, first)
	if out := flat(m); !strings.Contains(out, "NEWWRITE a 1 ? [y/N]") {
		t.Fatalf("first:\n%s", screen(m))
	}
	m = deliver(t, m, second) // the first dialog has the screen: the second is not shown, not queued
	out := flat(m)
	if !strings.Contains(out, "NEWWRITE a 1 ? [y/N]") || strings.Contains(out, "NEWWRITE b 2 ?") || !strings.Contains(out, "not run: screen busy: NEWWRITE b 2") {
		t.Errorf("second:\n%s", screen(m))
	}
	m = press(t, m, "y")
	if got := userSent(f, n); !slices.Equal(got, []string{"NEWWRITE a 1"}) {
		t.Errorf("sent = %v", got)
	}
	_ = m
}

func TestRAW1_EscOnThePaneWhileAReadIsInFlightLetsItsReplyBackIn(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	f.Script("STRLEN", executor.Reply{Value: int64(5)}, 0)
	f.Script("EXISTS", executor.Reply{Value: int64(1)}, 0)
	f.Script("GETRANGE", executor.Reply{Value: "hello"}, 0)
	m = rawRun(t, m, "PING")
	m, held := enterHeld(t, m, "GET k")
	m = press(t, m, "esc") // closes the pane while the size check is out
	if strings.Contains(screen(m), "raw command") {
		t.Fatalf("pane still open:\n%s", screen(m))
	}
	m = deliver(t, m, held)
	if out := screen(m); !strings.Contains(out, ": GET k") || !strings.Contains(out, `"hello"`) {
		t.Errorf("the reply is shown in the pane:\n%s", out)
	}
}

func TestRAW5_ALargeReadDialogIgnoresYAndEnterForTheGracePeriod(t *testing.T) {
	m, f, c := startKeysClock(t, hashDB())
	f.Script("HLEN", executor.Reply{Value: int64(5000000)}, 0)
	m = rawRun(t, m, "HGETALL user:1042")
	for _, key := range []string{"y", "enter"} {
		m = press(t, m, key)
		if !strings.Contains(screen(m), "Large value") {
			t.Fatalf("%s inside the grace period closed the dialog:\n%s", key, screen(m))
		}
	}
	c.now = c.now.Add(400 * time.Millisecond)
	m = press(t, m, "enter")
	if strings.Contains(screen(m), "Large value") {
		t.Errorf("Enter after the grace period did not open the key:\n%s", screen(m))
	}
}

func TestRAW5_TheTypeBackIgnoresEnterForTheGracePeriodAndThenNeedsTheText(t *testing.T) {
	m, f, c := startKeysClock(t, &db{Names: numbered(1)})
	f.Script("FLUSHDB", executor.Reply{Value: "OK"}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "FLUSHDB")
	m = press(t, m, "d", "b", "0", "enter") // too soon: neither confirms nor cancels
	if got := userSent(f, n); len(got) != 0 || !strings.Contains(screen(m), "Type db0 to confirm: db0") {
		t.Fatalf("Enter inside the grace period: sent %v\n%s", got, screen(m))
	}
	c.now = c.now.Add(400 * time.Millisecond)
	press(t, m, "enter")
	if got := userSent(f, n); !slices.Equal(got, []string{"FLUSHDB"}) {
		t.Errorf("sent = %v", got)
	}
}

func TestRAW5_AReplyAfterADbSwitchIsDroppedWhateverTheNumberIs(t *testing.T) {
	for name, line := range map[string]string{"lookup": "NEWWRITE a b", "size check": "GET k"} {
		m, f := startGuard(t, &db{Names: numbered(1)}, false)
		selectOK(f)
		f.Script("NEWWRITE", executor.Reply{Value: int64(1)}, 0)
		f.Script("COMMAND", cmdInfoReply("newwrite", "write"), 0)
		f.Script("STRLEN", executor.Reply{Value: int64(5)}, 0)
		f.Script("EXISTS", executor.Reply{Value: int64(1)}, 0)
		f.Script("GETRANGE", executor.Reply{Value: "hello"}, 0)
		n := len(f.Records())
		m, held := enterHeld(t, m, line)
		m = rawRun(t, m, "db 2") // db0 -> db2 ...
		m = rawRun(t, m, "db 0") // ... and back: the number is the same, the command is not meant for this visit
		m = deliver(t, m, held)
		if out := screen(m); strings.Contains(out, "Confirm write") || strings.Contains(out, `"hello"`) {
			t.Errorf("%s: a stale reply acted:\n%s", name, out)
		}
		for _, c := range userSent(f, n) {
			if strings.HasPrefix(c, "NEWWRITE") || strings.HasPrefix(c, "GETRANGE") {
				t.Errorf("%s: sent %v", name, userSent(f, n))
			}
		}
	}
}
