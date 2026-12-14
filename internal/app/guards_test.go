package app_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// startGuard is startKeys on a clock that moves a second on every look, so a
// dialog that a reply opened (and ignores y for the grace period) takes y at
// once. opts lets a test turn on read-only mode.
func startGuard(t *testing.T, d *db, readOnly bool) (tea.Model, *executor.Fake) {
	t.Helper()
	f := executor.NewFake(t)
	testkit.GuardValueReads(t, f)
	installDB(f, d)
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", ReadOnly: readOnly,
		Clock: &stepClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}})
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, f
}

// flat is the screen with the box borders taken out and the spaces folded, to
// look for a sentence that the box wrapped.
func flat(m tea.Model) string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┌", " ", "┐", " ", "└", " ", "┘", " ").Replace(screen(m))), " ")
}

func guardSentAfter(f *executor.Fake, n int) []string {
	var out []string
	for _, r := range f.Records()[n:] {
		if r.Sent() {
			out = append(out, r.Display())
		}
	}
	return out
}

func userSent(f *executor.Fake, n int) []string {
	var out []string
	for _, r := range f.Records()[n:] {
		if r.Sent() && !r.Auto {
			out = append(out, r.Display())
		}
	}
	return out
}

func commandInfoCalls(f *executor.Fake, name string) int {
	n := 0
	for _, r := range f.Records() {
		if r.Display() == "COMMAND INFO "+name {
			if !r.Auto {
				panic("COMMAND INFO must be an auto command")
			}
			n++
		}
	}
	return n
}

// infoReply is COMMAND INFO's answer for a command with these flags.
func cmdInfoReply(name string, flags ...any) executor.Reply {
	return executor.Reply{Value: []any{[]any{name, int64(-2), flags, int64(1), int64(1), int64(1), []any{}, []any{}, []any{}, []any{}}}}
}

func TestRAW5_KeysIsRefusedWithAHintAndNothingIsSent(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	n := len(f.Records())
	m = rawRun(t, m, "KEYS user:*")
	out := flat(m)
	for _, want := range []string{": KEYS user:*", "✗ KEYS scans the whole keyspace in one call and blocks the server", "Try: SCAN 0 MATCH user:* COUNT 200, or press / in the keys list"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen(m))
		}
	}
	if got := guardSentAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
	if _, bar := bars(m); !strings.Contains(bar, "refused") {
		t.Errorf("bar = %q", bar)
	}
}

func TestAC14_AdminAndBlockingCommandsAreRefusedAndNeverSent(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	n := len(f.Records())
	for line, want := range map[string]string{
		"DEBUG SLEEP 5":             "not available in tardis v1",
		"SHUTDOWN":                  "not available in tardis v1",
		"CONFIG SET maxmemory 1":    "not available in tardis v1",
		"MONITOR":                   "not available in tardis v1",
		"CLIENT KILL ID 1":          "not available in tardis v1",
		"ACL SETUSER u on":          "not available in tardis v1",
		"EVAL x 0":                  "server-side scripts",
		"BLPOP l 0":                 "blocking command",
		"XREAD BLOCK 0 STREAMS s $": "blocking command",
		"SELECT 3":                  "state of the connection",
		"SUBSCRIBE c":               "blocking command",
	} {
		m = rawRun(t, m, line)
		if out := flat(m); !strings.Contains(out, "✗ ") || !strings.Contains(out, want) {
			t.Errorf("%s: screen lacks %q:\n%s", line, want, screen(m))
		}
	}
	if got := guardSentAfter(f, n); len(got) != 0 {
		t.Errorf("refused commands were sent: %v", got)
	}
}

func TestAC13_DelIsShownRewrittenConfirmedAndSentAsUnlink(t *testing.T) {
	d := &db{Names: []string{"a", "b", "c"}}
	m, f := startGuard(t, d, false)
	n := len(f.Records())
	m = rawRun(t, m, "DEL a b")
	if got := userSent(f, n); len(got) != 0 {
		t.Fatalf("sent before y: %v", got)
	}
	out := flat(m)
	for _, want := range []string{"Confirm write", "DEL is sent as UNLINK", "UNLINK a b ? [y/N]"} {
		if !strings.Contains(out, want) {
			t.Errorf("dialog lacks %q:\n%s", want, screen(m))
		}
	}
	m = press(t, m, "y")
	if got := userSent(f, n); !slices.Equal(got, []string{"UNLINK a b"}) {
		t.Fatalf("sent = %v", got)
	}
	out = screen(m)
	for _, want := range []string{": DEL a b", "→ UNLINK a b", "(integer) 2"} {
		if !strings.Contains(out, want) {
			t.Errorf("pane lacks %q:\n%s", want, out)
		}
	}
	if _, bar := bars(m); !strings.Contains(bar, "UNLINK a b") || strings.Contains(bar, "DEL") {
		t.Errorf("bar = %q", bar)
	}
}

func TestAC13_DelCancelledSendsNothing(t *testing.T) {
	m, f := startGuard(t, &db{Names: []string{"a"}}, false)
	for _, key := range []string{"n", "esc", "enter"} {
		n := len(f.Records())
		m = rawRun(t, m, "DEL a")
		m = press(t, m, key)
		if got := userSent(f, n); len(got) != 0 || strings.Contains(screen(m), "Confirm write") {
			t.Errorf("%s: sent %v, screen:\n%s", key, got, screen(m))
		}
	}
}

func TestAC13_FlushdbNeedsTheDatabaseNameTypedBack(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("FLUSHDB", executor.Reply{Value: "OK"}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "FLUSHDB")
	out := flat(m)
	for _, want := range []string{"FLUSHDB deletes every key in db0", "Sends: FLUSHDB", "Type db0 to confirm:"} {
		if !strings.Contains(out, want) {
			t.Errorf("dialog lacks %q:\n%s", want, screen(m))
		}
	}
	for _, wrong := range []string{"db1", "DB0", "db", "", "db0 "} { // wrong text, or empty: cancels
		m = press(t, m, "ctrl+u")
		for _, r := range wrong {
			m = press(t, m, string(r))
		}
		m = press(t, m, "enter")
		if got := userSent(f, n); len(got) != 0 || strings.Contains(flat(m), "Type db0 to confirm") {
			t.Fatalf("%q: sent %v; screen:\n%s", wrong, got, screen(m))
		}
		m = rawRun(t, m, "FLUSHDB")
	}
	m = press(t, m, "d", "b", "0", "enter")
	if got := userSent(f, n); !slices.Equal(got, []string{"FLUSHDB"}) {
		t.Fatalf("sent = %v", got)
	}
	if out := screen(m); !strings.Contains(out, ": FLUSHDB") || !strings.Contains(out, `"OK"`) {
		t.Errorf("pane:\n%s", out)
	}
}

func TestAC13_EscCancelsTheTypeBackAndTheTextIsNotAKey(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(3)}, false)
	n := len(f.Records())
	m = rawRun(t, m, "FLUSHALL")
	m = press(t, m, "j", "d", "b", "0", "esc") // "j" must not reach the keys list
	if got := userSent(f, n); len(got) != 0 || strings.Contains(screen(m), "Type") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestAC13_FlushallAsksForAllAndFlushdbAsyncKeepsItsFlag(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("FLUSHALL", executor.Reply{Value: "OK"}, 0)
	f.Script("FLUSHDB", executor.Reply{Value: "OK"}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "FLUSHALL")
	if out := flat(m); !strings.Contains(out, "FLUSHALL deletes every key in every database") || !strings.Contains(out, "Type all to confirm:") {
		t.Errorf("dialog:\n%s", screen(m))
	}
	m = press(t, m, "d", "b", "0", "enter") // the database name is not what FLUSHALL wants
	if got := userSent(f, n); len(got) != 0 {
		t.Fatalf("db0 confirmed a FLUSHALL: %v", got)
	}
	m = rawRun(t, m, "FLUSHALL")
	m = press(t, m, "a", "l", "l", "enter")
	m = rawRun(t, m, "flushdb async")
	if out := flat(m); !strings.Contains(out, "Sends: flushdb async") {
		t.Errorf("the dialog shows the exact command:\n%s", screen(m))
	}
	press(t, m, "d", "b", "0", "enter")
	if got := userSent(f, n); !slices.Equal(got, []string{"FLUSHALL", "flushdb async"}) {
		t.Errorf("sent = %v", got)
	}
}

func TestAC13_AConfirmedFlushPassesTheTraceCheckAndAnUnconfirmedOneFails(t *testing.T) {
	// The first: a Fake that NewFake armed; the whole suite would fail at cleanup otherwise.
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("FLUSHDB", executor.Reply{Value: "OK"}, 0)
	m = rawRun(t, m, "FLUSHDB")
	press(t, m, "d", "b", "0", "enter")
	if got := executor.ForbiddenIn(f.Records()); len(got) != 0 {
		t.Errorf("a confirmed FLUSHDB was flagged: %v", got)
	}
	// An unconfirmed one (sent by anything but the type-back) is flagged.
	g := executor.NewFake(&recordingTB{})
	g.Script("FLUSHDB", executor.Reply{Value: "OK"}, 0)
	g.Do(t.Context(), executor.Cmd{Args: []any{"FLUSHDB"}})
	if got := executor.ForbiddenIn(g.Records()); len(got) != 1 {
		t.Errorf("an unconfirmed FLUSHDB was not flagged: %v", got)
	}
}

// recordingTB lets a test send a forbidden command to a Fake without failing itself.
type recordingTB struct{}

func (*recordingTB) Helper()               {}
func (*recordingTB) Cleanup(func())        {}
func (*recordingTB) Errorf(string, ...any) {}

func TestNFR10_NoGuardedCommandIsEverSentAsTyped(t *testing.T) {
	d := hashDB(testkit.Field{Name: "a", Value: "1"})
	m, f := startGuard(t, d, false)
	f.Script("FLUSHDB", executor.Reply{Value: "OK"}, 0)
	f.Script("FLUSHALL", executor.Reply{Value: "OK"}, 0)
	for _, line := range []string{"DEL k", "FLUSHDB", "FLUSHALL", "KEYS *", "HGETALL user:1042", "GET k", "DEBUG HELP"} {
		m = rawRun(t, m, line)
		m = press(t, m, "y")        // a confirm dialog sends its rewritten form
		m = press(t, m, "esc", "n") // a type-back dialog is cancelled
	}
	if bad := executor.ForbiddenIn(f.Records()); len(bad) != 0 {
		t.Errorf("forbidden commands were sent: %v", bad)
	}
}

func TestVIEW2_AWholeHashReadIsSizeCheckedAndSentBounded(t *testing.T) {
	d := hashDB(testkit.Field{Name: "name", Value: "Ada"}, testkit.Field{Name: "city", Value: "London"})
	m, f := startGuard(t, d, false)
	n := len(f.Records())
	m = rawRun(t, m, "HGETALL user:1042")
	if got := userSent(f, n); !slices.Equal(got, []string{"HSCAN user:1042 0 COUNT 1000"}) {
		t.Fatalf("sent = %v", got)
	}
	out := screen(m)
	for _, want := range []string{": HGETALL user:1042", "→ HSCAN user:1042 0 COUNT 1000", `"name"`} {
		if !strings.Contains(out, want) {
			t.Errorf("pane lacks %q:\n%s", want, out)
		}
	}
	var checks []string
	for _, r := range f.Records()[n:] {
		if r.Display() == "HLEN user:1042" {
			checks = append(checks, r.Display())
			if !r.Auto {
				t.Errorf("the size check is tardis's own call, not the user's")
			}
		}
	}
	if len(checks) != 1 {
		t.Errorf("size checks = %v", checks)
	}
}

func TestVIEW2_ALargeHashOffersThePagedViewInsteadOfTheRead(t *testing.T) {
	d := hashDB(testkit.Field{Name: "name", Value: "Ada"}, testkit.Field{Name: "city", Value: "London"})
	m, f := startGuard(t, d, false)
	f.Script("HLEN", executor.Reply{Value: int64(5000000)}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "HGETALL user:1042")
	out := flat(m)
	for _, want := range []string{"user:1042 has 5,000,000 fields", "Open it in the paged view?"} {
		if !strings.Contains(out, want) {
			t.Errorf("dialog lacks %q:\n%s", want, screen(m))
		}
	}
	if got := userSent(f, n); len(got) != 0 {
		t.Fatalf("sent %v", got)
	}
	// n cancels and sends nothing.
	if m2 := press(t, m, "n"); strings.Contains(screen(m2), "paged view") || len(userSent(f, n)) != 0 {
		t.Errorf("n: %s", screen(m2))
	}
	if m2 := press(t, m, "esc"); strings.Contains(screen(m2), "paged view") || len(userSent(f, n)) != 0 {
		t.Errorf("esc: %s", screen(m2))
	}
	for _, key := range []string{"y", "enter"} {
		m2 := press(t, m, key)
		out := screen(m2)
		if !strings.Contains(out, "user:1042  hash") || strings.Contains(out, "paged view?") {
			t.Errorf("%s did not open the key:\n%s", key, out)
		}
		if got := userSent(f, n); slices.Contains(got, "HGETALL user:1042") || slices.Contains(got, "HSCAN user:1042 0 COUNT 1000") && !slices.Contains(got, "TYPE user:1042") {
			t.Errorf("%s: the raw command was sent anyway: %v", key, got)
		}
	}
}

func TestVIEW2_GetReadsAtMostOnePageAndAskedFirst(t *testing.T) {
	m, f := startGuard(t, stringDB("hello"), false)
	n := len(f.Records())
	m = rawRun(t, m, "GET k")
	if got := userSent(f, n); !slices.Equal(got, []string{"GETRANGE k 0 65535"}) {
		t.Fatalf("sent = %v", got)
	}
	if out := screen(m); !strings.Contains(out, "→ GETRANGE k 0 65535") {
		t.Errorf("pane:\n%s", out)
	}
	// The string grew to 5 MB: over a page, so the dialog, not a read.
	f.Script("STRLEN", executor.Reply{Value: int64(5 << 20)}, 0)
	n = len(f.Records())
	m = rawRun(t, m, "GET k")
	if out := flat(m); !strings.Contains(out, "k is 5,242,880 bytes") || len(userSent(f, n)) != 0 {
		t.Errorf("dialog:\n%s\nsent %v", screen(m), userSent(f, n))
	}
}

func TestVIEW2_ASizeCheckThatFailsShowsTheErrorAndSendsNothing(t *testing.T) {
	m, f := startGuard(t, stringDB("hello"), false)
	f.Script("STRLEN", executor.Reply{Err: errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "GET k")
	if got := userSent(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
	if out := screen(m); !strings.Contains(out, "(error) WRONGTYPE") || !strings.Contains(out, ": GET k") {
		t.Errorf("pane:\n%s", out)
	}
}

func TestVIEW2_RangesAreBoundedAndCheckedBeforeTheyAreSent(t *testing.T) {
	d := &db{Names: []string{"q"}, Lists: map[string][]string{"q": {"a", "b", "c"}}}
	m, f := startGuard(t, d, false)
	n := len(f.Records())
	m = rawRun(t, m, "LRANGE q 0 -1")
	if got := userSent(f, n); !slices.Equal(got, []string{"LRANGE q 0 999"}) {
		t.Errorf("sent = %v", got)
	}
	rawRun(t, m, "LRANGE q 0 1") // already a small window: as typed
	if got := userSent(f, n); !slices.Equal(got, []string{"LRANGE q 0 999", "LRANGE q 0 1"}) {
		t.Errorf("sent = %v", got)
	}
}

func TestRAW8_CommandInfoDecidesWhatIsAWriteAndIsAskedOncePerName(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("COMMAND", cmdInfoReply("newwrite", "write", "denyoom", "fast"), 0)
	f.Script("NEWWRITE", executor.Reply{Value: int64(1)}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "NEWWRITE l a")
	if !strings.Contains(flat(m), "NEWWRITE l a ? [y/N]") {
		t.Fatalf("a write is confirmed:\n%s", screen(m))
	}
	m = press(t, m, "y")
	m = rawRun(t, m, "NEWWRITE l b")
	press(t, m, "y")
	if got := userSent(f, n); !slices.Equal(got, []string{"NEWWRITE l a", "NEWWRITE l b"}) {
		t.Errorf("sent = %v", got)
	}
	if c := commandInfoCalls(f, "newwrite"); c != 1 {
		t.Errorf("COMMAND INFO newwrite was sent %d times", c)
	}
}

// A command the built-in list knows as a write needs no lookup: the server may
// promote a command to a write but never demote one.
func TestRAW8_AKnownWriteIsNotLookedUpAndAFlagCannotDemoteIt(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("COMMAND", cmdInfoReply("lpush", "readonly"), 0) // a lying proxy
	m = rawRun(t, m, "LPUSH l a")
	if !strings.Contains(flat(m), "LPUSH l a ? [y/N]") || commandInfoCalls(f, "lpush") != 0 {
		t.Errorf("LPUSH (lookups %d):\n%s", commandInfoCalls(f, "lpush"), screen(m))
	}
}

func TestRAW8_AServerThatSaysReadonlyOverridesTheBuiltInList(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("COMMAND", cmdInfoReply("zzread", "readonly", "fast"), 0)
	f.Script("ZZREAD", executor.Reply{Value: int64(7)}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "ZZREAD x")
	if got := userSent(f, n); !slices.Equal(got, []string{"ZZREAD x"}) || strings.Contains(screen(m), "Confirm") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestRAW8_WithoutCommandInfoTheBuiltInListAndUnknownCommandsAreWrites(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false) // COMMAND has no scripted reply: an error
	f.Script("SET", executor.Reply{Value: "OK"}, 0)
	f.Script("TTL", executor.Reply{Value: int64(5)}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "SET k v")
	if !strings.Contains(flat(m), "SET k v ? [y/N]") {
		t.Errorf("SET:\n%s", screen(m))
	}
	m = press(t, m, "n")
	m = rawRun(t, m, "TTL k") // a known read: no dialog
	if strings.Contains(screen(m), "Confirm") || !slices.Equal(userSent(f, n), []string{"TTL k"}) {
		t.Errorf("TTL:\n%s", screen(m))
	}
	m = rawRun(t, m, "NEWTHING a b")
	if !strings.Contains(flat(m), "NEWTHING a b ? [y/N]") {
		t.Errorf("an unknown command is a write:\n%s", screen(m))
	}
	if commandInfoCalls(f, "ttl") != 1 || commandInfoCalls(f, "set") != 0 || commandInfoCalls(f, "newthing") != 1 {
		t.Errorf("one lookup per name the list does not know as a write: ttl %d set %d newthing %d", commandInfoCalls(f, "ttl"), commandInfoCalls(f, "set"), commandInfoCalls(f, "newthing"))
	}
}

func TestRAW6_AConfirmedWriteReplyGoesToThePaneNotAFlash(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("SET", executor.Reply{Value: "OK"}, 0)
	m = rawRun(t, m, "SET k v")
	m = press(t, m, "y")
	out := screen(m)
	if !strings.Contains(out, "raw command") || !strings.Contains(out, ": SET k v") || !strings.Contains(out, `"OK"`) {
		t.Errorf("pane:\n%s", out)
	}
}

func TestRAW6_ARedisErrorOfAConfirmedWriteShowsInThePane(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("LPUSH", executor.Reply{Err: errors.New("WRONGTYPE Operation against a key holding the wrong kind of value")}, 0)
	m = rawRun(t, m, "LPUSH k a")
	m = press(t, m, "y")
	out := screen(m)
	if !strings.Contains(out, "(error) WRONGTYPE Operation against a key holding the wrong kind of value") || !strings.Contains(out, ": LPUSH k a") {
		t.Errorf("pane:\n%s", out)
	}
}

func TestRAW6_ADialogOpenedByTheLookupIgnoresYForTheGracePeriod(t *testing.T) {
	m, f, c := startKeysClock(t, &db{Names: numbered(1)})
	f.Script("NEWWRITE", executor.Reply{Value: "OK"}, 0)
	f.Script("COMMAND", cmdInfoReply("newwrite", "write"), 0)
	n := len(f.Records())
	m = rawRun(t, m, "NEWWRITE k v")
	m = press(t, m, "y") // typed for something else, before the dialog could be read
	if got := userSent(f, n); len(got) != 0 || !strings.Contains(flat(m), "NEWWRITE k v ?") {
		t.Fatalf("y inside the grace period: sent %v\n%s", got, screen(m))
	}
	c.now = c.now.Add(400 * time.Millisecond)
	press(t, m, "y")
	if got := userSent(f, n); !slices.Equal(got, []string{"NEWWRITE k v"}) {
		t.Errorf("sent = %v", got)
	}
}

func TestREAD2_AWriteIsRefusedInReadOnlyMode(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, true)
	f.Script("TTL", executor.Reply{Value: int64(5)}, 0)
	n := len(f.Records())
	for _, line := range []string{"SET k v", "DEL k", "FLUSHDB", "FLUSHALL", "LPUSH l a"} {
		m = rawRun(t, m, line)
		name, _, _ := strings.Cut(line, " ")
		if out := flat(m); !strings.Contains(out, "✗ read-only mode: "+name+" would change data") || strings.Contains(out, "Confirm") || strings.Contains(out, "Type ") {
			t.Errorf("%s:\n%s", line, screen(m))
		}
	}
	if got := userSent(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
	rawRun(t, m, "TTL k") // reads still run
	if got := userSent(f, n); !slices.Equal(got, []string{"TTL k"}) {
		t.Errorf("read sent = %v", got)
	}
}

func TestRAW5_ACancelledLookupDialogDoesNotLeakWhenTheDatabaseChangedMeanwhile(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.Script("SELECT", executor.Reply{Value: "OK"}, 0)
	f.Script("SET", executor.Reply{Value: "OK"}, 0)
	m = rawRun(t, m, "SET k v")
	m = press(t, m, "esc")
	m = rawRun(t, m, "db 2")
	press(t, m, "y")
	for _, r := range f.Records() {
		if r.Sent() && r.Display() == "SET k v" {
			t.Errorf("SET sent after the dialog was cancelled")
		}
	}
}

func TestRAW9_SizeCheckedReadsCanBeReadInPlaceAfterTheCheck(t *testing.T) {
	d := hashDB(testkit.Field{Name: "name", Value: "Ada"})
	m, f := startGuard(t, d, false)
	f.Script("HSTRLEN", executor.Reply{Value: int64(3)}, 0)
	f.Script("HGET", executor.Reply{Value: "Ada"}, 0)
	n := len(f.Records())
	m = rawRun(t, m, "HGET user:1042 name")
	if got := userSent(f, n); !slices.Equal(got, []string{"HGET user:1042 name"}) {
		t.Errorf("sent = %v", got)
	}
	f.Script("HSTRLEN", executor.Reply{Value: int64(10 << 20)}, 0)
	n = len(f.Records())
	m = rawRun(t, m, "HGET user:1042 name")
	if out := flat(m); !strings.Contains(out, "field name of user:1042 is 10,485,760 bytes") || len(userSent(f, n)) != 0 {
		t.Errorf("dialog:\n%s", screen(m))
	}
}

func TestGolden_Guards(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		name := fmt.Sprintf("%dx%d", size[0], size[1])
		shots := map[string]func(m tea.Model, f *executor.Fake) tea.Model{
			"guard_keys": func(m tea.Model, f *executor.Fake) tea.Model { return rawRun(t, m, "KEYS user:*") },
			"guard_del":  func(m tea.Model, f *executor.Fake) tea.Model { return rawRun(t, m, "DEL session:1042 user:1042") },
			"guard_flushdb": func(m tea.Model, f *executor.Fake) tea.Model {
				return press(t, rawRun(t, m, "FLUSHDB"), "d", "b")
			},
			"guard_large": func(m tea.Model, f *executor.Fake) tea.Model {
				f.Script("HLEN", executor.Reply{Value: int64(5000000)}, 0)
				return rawRun(t, m, "HGETALL user:1042")
			},
		}
		for shot, do := range shots {
			t.Run(shot+"_"+name, func(t *testing.T) {
				d := hashDB(testkit.Field{Name: "name", Value: "Ada"})
				d.Names = []string{"session:1042", "user:1042"}
				m, f := startGuard(t, d, false)
				m, _ = run(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				testkit.Golden(t, fmt.Sprintf("testdata/%s_%s.golden", shot, name), screen(do(m, f))+"\n")
			})
		}
	}
}
