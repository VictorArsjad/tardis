package testkit_test

import (
	"context"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

func send(f *executor.Fake, args ...any) {
	f.Script(args[0].(string), executor.Reply{Value: "OK"}, 0)
	f.Do(context.Background(), executor.Cmd{Args: args})
}

// NFR-10: the trace check must fire for every forbidden command.
func TestNFR10_TraceCheckFiresOnForbiddenCommands(t *testing.T) {
	forbidden := [][]any{
		{"KEYS", "*"}, {"keys", "a*"}, {"DEL", "k"}, {"FLUSHALL"}, {"FLUSHDB"},
		{"DEBUG", "SLEEP", 0}, {"SHUTDOWN"}, {"CONFIG", "SET", "maxmemory", "1"},
		{"config", "rewrite"}, {"MONITOR"}, {"SAVE"}, {"REPLICAOF", "h", 1}, {"SLAVEOF", "NO", "ONE"},
		{"CLUSTER", "ADDSLOTS", 1}, {"CLUSTER", "FAILOVER"}, {"ACL", "SETUSER", "u"}, {"ACL", "DELUSER", "u"},
		{"CLIENT", "KILL", "x"}, {"CLIENT", "PAUSE", 10},
	}
	for _, args := range forbidden {
		f := executor.NewFake(&recTB{})
		send(f, args...)
		if v := testkit.ForbiddenSent(f); len(v) != 1 {
			t.Errorf("%v: want 1 violation, got %v", args, v)
		}
	}
}

func TestNFR10_TraceCheckAllowsSafeCommands(t *testing.T) {
	f := executor.NewFake(&recTB{})
	for _, args := range [][]any{
		{"PING"}, {"SCAN", 0, "MATCH", "a*"}, {"UNLINK", "k"}, {"CONFIG", "GET", "maxmemory"},
		{"CLUSTER", "INFO"}, {"CLIENT", "LIST"}, {"ACL", "WHOAMI"}, {"GET", "DEL"},
	} {
		send(f, args...)
	}
	if v := testkit.ForbiddenSent(f); len(v) != 0 {
		t.Errorf("unexpected violations: %v", v)
	}
}

// recTB is a TB that records failures instead of failing the real test.
type recTB struct {
	cleanups []func()
	errs     []string
	skipped  string
	fatal    string
}

func (r *recTB) Helper()                   {}
func (r *recTB) Cleanup(f func())          { r.cleanups = append(r.cleanups, f) }
func (r *recTB) Errorf(f string, a ...any) { r.errs = append(r.errs, sprintf(f, a...)) }
func (r *recTB) Skipf(f string, a ...any)  { r.skipped = sprintf(f, a...) }
func (r *recTB) Fatalf(f string, a ...any) { r.fatal = sprintf(f, a...) }
func (r *recTB) runCleanups() {
	for i := len(r.cleanups) - 1; i >= 0; i-- {
		r.cleanups[i]()
	}
}

// The deliberate test: a test that sends KEYS must fail at cleanup.
func TestNFR10_GuardFailsTestThatSentKeys(t *testing.T) {
	f := executor.NewFake(&recTB{})
	tb := &recTB{}
	testkit.Guard(tb, f)
	send(f, "KEYS", "*")
	tb.runCleanups()
	if len(tb.errs) != 1 || !strings.Contains(tb.errs[0], "KEYS *") {
		t.Fatalf("Guard did not fire: %v", tb.errs)
	}
}

func TestNFR10_GuardQuietWhenClean(t *testing.T) {
	f := executor.NewFake(&recTB{})
	tb := &recTB{}
	testkit.Guard(tb, f)
	send(f, "PING")
	tb.runCleanups()
	if len(tb.errs) != 0 {
		t.Fatalf("Guard fired on a clean test: %v", tb.errs)
	}
}

// A Fake registers the forbidden-command check itself: no Guard call to forget.
func TestNFR10_NewFakeGuardsItself(t *testing.T) {
	tb := &recTB{}
	f := executor.NewFake(tb)
	send(f, "KEYS", "*")
	tb.runCleanups()
	if len(tb.errs) != 1 || !strings.Contains(tb.errs[0], "KEYS *") {
		t.Fatalf("NewFake did not guard: %v", tb.errs)
	}
}

func TestNFR10_NewFakeQuietWhenClean(t *testing.T) {
	tb := &recTB{}
	f := executor.NewFake(tb)
	send(f, "SCAN", 0, "COUNT", 200)
	tb.runCleanups()
	if len(tb.errs) != 0 {
		t.Fatalf("NewFake guard fired on a clean test: %v", tb.errs)
	}
}
