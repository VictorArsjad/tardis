package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

const (
	nopermInfo   = "NOPERM this user has no permissions to run the 'info' command"
	nopermUnlink = "NOPERM this user has no permissions to run the 'unlink' command"
	unknownCmd   = "ERR unknown command 'INFO', with args beginning with: "
)

func denied(f *executor.Fake, cmd, text string) {
	f.Script(cmd, executor.Reply{Err: errors.New(text)}, time.Millisecond)
}

// flashesOver reads the top border now and after each flash expires, until
// none is left: every flash that was queued, in order.
func flashesOver(t *testing.T, m tea.Model, c *clock) (string, tea.Model) {
	t.Helper()
	var all []string
	for range 12 {
		all = append(all, topLine(m))
		if !slicesContains(c.waits, 3*time.Second) {
			break
		}
		m = c.fireWait(t, m, 3*time.Second)
	}
	return strings.Join(all, "\n"), m
}

func slicesContains(ws []time.Duration, d time.Duration) bool {
	for _, w := range ws {
		if w == d {
			return true
		}
	}
	return false
}

// startDenied is startKeysClock with the given commands refused from the first
// call on (name, reply text pairs).
func startDenied(t *testing.T, d *db, pairs ...string) (tea.Model, *executor.Fake, *clock) {
	t.Helper()
	f := executor.NewFake(t)
	testkit.GuardValueReads(t, f)
	installDB(f, d)
	for i := 0; i < len(pairs); i += 2 {
		denied(f, pairs[i], pairs[i+1])
	}
	c := &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: c})
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 200, Height: 30})
	return m, f, c
}

// wide is a model on a terminal wide enough that a flash is not cut.
func wide(t *testing.T, m tea.Model) tea.Model { return resizeTo(t, m, 200, 30) }

// CAP-3: INFO is not served: the header fields it fills show "-", the key
// count still shows, the header is not stale, and INFO is not asked again.
func TestCAP3_InfoDeniedShowsDashesAndIsNotRetried(t *testing.T) {
	f := headerFake(t)
	denied(f, "INFO", nopermInfo)
	m, c := startClock(t, f)
	want := []string{
		" Server:  127.0.0.1:6379 db0    Keys:    42",
		" Version: -                     Memory:  -",
		" Role:    -                     Clients: -",
	}
	got := headerRows(m)
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %q\nwant    %q", i, got[i], want[i])
		}
	}
	if strings.Contains(strings.Join(got, "\n"), "stale") {
		t.Errorf("a missing INFO is not a failed refresh: %v", got)
	}
	for range 3 {
		m = c.fireWait(t, m, 5*time.Second)
	}
	if n := autoCount(f, "INFO"); n != 1 {
		t.Errorf("INFO was sent %d times, want once", n)
	}
	if n := autoCount(f, "DBSIZE"); n != 4 {
		t.Errorf("DBSIZE was sent %d times, want 4 (the key count keeps refreshing)", n)
	}
	if got := headerLine(m); !strings.Contains(got, "Keys:    42") || strings.Contains(got, "stale") {
		t.Errorf("header = %q", got)
	}
}

// CAP-3: DBSIZE is not served: the key count shows "-".
func TestCAP3_DbsizeDeniedShowsDashForTheKeyCount(t *testing.T) {
	f := headerFake(t)
	denied(f, "DBSIZE", "ERR unknown command 'DBSIZE'")
	m, c := startClock(t, f)
	m = c.fireWait(t, m, 5*time.Second)
	got := headerLine(m)
	if !strings.Contains(got, "Keys:    -") || !strings.Contains(got, "Clients: 3") || strings.Contains(got, "stale") {
		t.Errorf("header = %q", got)
	}
	if n := autoCount(f, "DBSIZE"); n != 1 {
		t.Errorf("DBSIZE was sent %d times, want once", n)
	}
	if n := autoCount(f, "INFO"); n != 2 {
		t.Errorf("INFO was sent %d times, want 2", n)
	}
}

// CAP-2: one flash per feature, in the words of the reply: NOPERM names the
// user's missing right, anything else says the instance lacks the command.
func TestCAP2_OneFlashPerFeatureWithTheRightWords(t *testing.T) {
	for name, tc := range map[string]struct{ reply, flash string }{
		"noperm":  {nopermInfo, "NOPERM: INFO not allowed for this user; header fields show -"},
		"unknown": {unknownCmd, "INFO not available on this instance; header fields show -"},
	} {
		t.Run(name, func(t *testing.T) {
			f := headerFake(t)
			denied(f, "INFO", tc.reply)
			m, c := startClock(t, f)
			m = wide(t, m)
			for range 3 { // the refreshes that follow must not say it again
				m = c.fireWait(t, m, 5*time.Second)
			}
			all, _ := flashesOver(t, m, c)
			if n := strings.Count(all, tc.flash); n != 1 {
				t.Errorf("the flash %q was shown %d times in\n%s", tc.flash, n, all)
			}
			if strings.Count(all, "INFO") != 1 {
				t.Errorf("INFO is mentioned more than once in\n%s", all)
			}
		})
	}
}

// CAP-1: EXISTS is not served: the exact-name pin is skipped, the filter still
// SCANs and finds the key, and EXISTS is not asked again.
func TestCAP1_ExistsDeniedSkipsThePinAndTheFilterStillScans(t *testing.T) {
	m, f := startKeys(t, filterDB())
	denied(f, "EXISTS", "ERR unknown command 'EXISTS'")
	m = wide(t, m)
	m = press(t, m, "/", "u", "s", "e", "r", "enter")
	if row := rowWith(screen(m), "user:1"); row == "" {
		t.Errorf("the filter did not list the keys:\n%s", screen(m))
	}
	if b := topBorder(m); !strings.Contains(b, "EXISTS not available on this instance; exact-name pin off") || strings.Contains(b, "failed") {
		t.Errorf("border = %q", b)
	}
	n := len(f.Records())
	m = press(t, m, "ctrl+r")
	press(t, m, "/", "ctrl+u", "z", "z", "z", "enter")
	for _, c := range cmdsAfter(f, n) {
		if strings.HasPrefix(c, "EXISTS ") {
			t.Errorf("EXISTS was sent again: %s", c)
		}
	}
	if got := scans(f); !strings.Contains(strings.Join(got, "|"), "SCAN 0 MATCH *user* COUNT 200") {
		t.Errorf("scans = %v", got)
	}
}

// CAP-6: STRLEN is not served: the key opens with a bounded read and its title
// says `size ?`; the next open does not ask again.
func TestCAP6_StrlenDeniedOpensWithSizeUnknown(t *testing.T) {
	m, f := startKeys(t, stringDB("hello"))
	denied(f, "STRLEN", "ERR unknown command 'STRLEN'")
	m = wide(t, m)
	m = press(t, m, "enter")
	if rowWith(screen(m), "hello") == "" {
		t.Errorf("the value is not shown:\n%s", screen(m))
	}
	top, _ := borders(m)
	if !strings.Contains(top, "k  string  size ?  TTL") {
		t.Errorf("title = %q, want `size ?` in place of the size", top)
	}
	if !strings.Contains(top, "STRLEN not available on this instance; sizes show ?") {
		t.Errorf("title = %q, want the flash", top)
	}
	for _, c := range cmdsAfter(f, 0) {
		if strings.HasPrefix(c, "GETRANGE") && !strings.HasSuffix(c, " 0 65535") && !strings.HasSuffix(c, " 0 3") { // the page, or the HyperLogLog probe
			t.Errorf("the read is not bounded: %s", c)
		}
	}
	n := len(f.Records())
	m = press(t, m, "esc", "enter")
	for _, c := range cmdsAfter(f, n) {
		if strings.HasPrefix(c, "STRLEN") {
			t.Errorf("STRLEN was sent again: %s", c)
		}
	}
	if top, _ := borders(m); !strings.Contains(top, "size ?") {
		t.Errorf("title = %q", top)
	}
}

// CAP-6 for a collection: HLEN is not served, the first window is still read.
func TestCAP6_HlenDeniedOpensTheHashWithSizeUnknown(t *testing.T) {
	m, f := startKeys(t, writeDB())
	denied(f, "HLEN", "NOPERM this user has no permissions to run the 'hlen' command")
	m = wide(t, m)
	m = press(t, m, "enter")
	if !hasLine(m, "name  ada") && rowWith(screen(m), "ada") == "" {
		t.Errorf("the hash is not shown:\n%s", screen(m))
	}
	if top, _ := borders(m); !strings.Contains(top, "size ?") {
		t.Errorf("title = %q", top)
	}
}

// CAP-1, CAP-4: UNLINK is refused with NOPERM when `d` is confirmed: one flash,
// `d` leaves the hint bar, a press of it says why, the help marks the row.
func TestCAP1_UnlinkDeniedHidesDeleteAndSaysWhy(t *testing.T) {
	m, f, c := startKeysClock(t, writeDB())
	denied(f, "UNLINK", nopermUnlink)
	m = wide(t, m)
	if hint, _ := bars(m); !strings.Contains(hint, "d delete") {
		t.Fatalf("hint bar = %q, want d delete before the refusal", hint)
	}
	m = press(t, m, "d", "y")
	all, m := flashesOver(t, m, c)
	if n := strings.Count(all, "NOPERM"); n != 1 || !strings.Contains(all, "NOPERM: UNLINK not allowed for this user; d hidden") {
		t.Errorf("want the refusal flashed once, got:\n%s", all)
	}
	if hint, _ := bars(m); strings.Contains(hint, "delete") || !strings.Contains(hint, "? help") {
		t.Errorf("hint bar = %q, want d hidden", hint)
	}
	n := len(f.Records())
	m = press(t, m, "d")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("a hidden key sent %v", got)
	}
	if dialogLines(m) != nil {
		t.Errorf("a hidden key opened the confirm dialog:\n%s", screen(m))
	}
	all, m = flashesOver(t, m, c)
	if !strings.Contains(all, "d: UNLINK unavailable here: NOPERM this user has no permissions to run the 'unlink' command") {
		t.Errorf("pressing d must say why: %q", all)
	}
	m = press(t, m, "?")
	row := rowWith(screen(m), "delete key")
	if !strings.Contains(row, "unavailable here: NOPERM this user has no permissions to run the 'unlink' command") {
		t.Errorf("help row = %q", row)
	}
}

// CAP-4: a refused command of another feature is listed too, and the rows of
// the features that work are not.
func TestCAP4_HelpListsOnlyTheUnavailableRows(t *testing.T) {
	m, f := startKeys(t, writeDB())
	denied(f, "EXPIRE", "ERR unknown command 'EXPIRE'")
	m = wide(t, m)
	m = press(t, m, "t", "9", "0", "enter", "y") // t: EXPIRE → refused
	m = press(t, m, "?")
	if row := rowWith(screen(m), "set TTL"); !strings.Contains(row, "unavailable here: ERR unknown command 'EXPIRE'") {
		t.Errorf("t row = %q", row)
	}
	if row := rowWith(screen(m), "delete key"); strings.Contains(row, "unavailable") || !strings.Contains(row, "UNLINK key") {
		t.Errorf("d row = %q", row)
	}
	if row := rowWith(screen(m), "remove the TTL"); strings.Contains(row, "unavailable") {
		t.Errorf("p row = %q: PERSIST was not refused", row)
	}
}

// CAP-5: SCAN is refused: a full-screen error with the reason, any key exits.
func TestCAP5_ScanRefusedShowsTheErrorScreen(t *testing.T) {
	f := executor.NewFake(t)
	scriptServer(f)
	denied(f, "SCAN", "NOPERM this user has no permissions to run the 'scan' command")
	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	out := screen(m)
	for _, want := range []string{
		"SCAN is not available on this instance, so tardis cannot list keys.",
		"NOPERM this user has no permissions to run the 'scan' command",
		"Press any key to exit.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "KEYS") || strings.Contains(out, "Server:") {
		t.Errorf("the error screen replaces the UI:\n%s", out)
	}
	type failer interface{ Failure() error }
	fm, ok := m.(failer)
	if !ok || fm.Failure() == nil || !strings.Contains(fm.Failure().Error(), "SCAN") {
		t.Errorf("the model must report the failure for the exit code: %v", m)
	}
	m, quit := run(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"})
	if !quit {
		t.Error("any key must exit")
	}
	_ = m
}

// CAP-5: a refused SCAN is not the same as a LOADING one (a data error): that
// is the ordinary failed-page flash and the UI stays.
func TestCAP5_OtherScanErrorsKeepTheUI(t *testing.T) {
	f := executor.NewFake(t)
	scriptServer(f)
	f.Script("SCAN", executor.Reply{Err: errors.New("LOADING Redis is loading the dataset in memory")}, 0)
	m := start(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if out := screen(m); strings.Contains(out, "Press any key to exit") || !strings.Contains(out, "KEYS") {
		t.Errorf("screen:\n%s", out)
	}
}

// CAP-1: only the server's replies count. A guard refusal of a raw command and
// a lost connection leave every feature available.
func TestCAP1_RefusalsAndNetworkFaultsDoNotMarkFeatures(t *testing.T) {
	f := headerFake(t)
	m, c := startClock(t, f)
	m = press(t, m, ":", "k", "e", "y", "s", " ", "*", "enter", "esc")
	if lines := screen(m); !strings.Contains(lines, "KEYS") || strings.Contains(lines, "Raw") {
		t.Fatalf("the raw pane is still open:\n%s", lines)
	}
	if refused := slicesContainsRefused(f); !refused {
		t.Fatal("the guard did not refuse KEYS: the test proves nothing")
	}
	f.Script("INFO", executor.Reply{Err: errors.New("read tcp 127.0.0.1:1->127.0.0.1:6379: connection reset by peer")}, 0)
	m = c.fireWait(t, m, 5*time.Second)
	f.Script("INFO", executor.Reply{Value: infoReply}, 0)
	m = c.fireWait(t, m, app.RetryFirst) // the retry probe reconnects
	n := autoCount(f, "INFO")
	m = c.fireWait(t, m, 5*time.Second)
	if autoCount(f, "INFO") != n+1 {
		t.Errorf("INFO stopped being asked after a refusal and a lost connection")
	}
	if got := headerLine(m); !strings.Contains(got, "Redis 7.4.1") {
		t.Errorf("header = %q", got)
	}
	if b, _ := flashesOver(t, m, c); strings.Contains(b, "not available") || strings.Contains(b, "not allowed") {
		t.Errorf("a feature was flashed unavailable: %s", b)
	}
}

// CAP-1: the registry never flips back. A later good reply to the same command
// (an ACL changed meanwhile) does not bring the feature back.
func TestCAP1_AnUnavailableFeatureStaysUnavailableForTheSession(t *testing.T) {
	f := headerFake(t)
	denied(f, "INFO", nopermInfo)
	m, c := startClock(t, f)
	f.Script("INFO", executor.Reply{Value: infoReply}, 0) // the ACL was loosened
	m = c.fireWait(t, m, 5*time.Second)
	if got := headerLine(m); !strings.Contains(got, "Version: -") {
		t.Errorf("header = %q", got)
	}
	if n := autoCount(f, "INFO"); n != 1 {
		t.Errorf("INFO was sent %d times", n)
	}
}

// AC-16 at model level: a user without INFO, DBSIZE and UNLINK. No crash, one
// flash per disabled feature, "-" in the header, `d` hidden.
func TestAC16_RestrictedUserDegradesWithoutCrashing(t *testing.T) {
	m, f, c := startDenied(t, writeDB(), "INFO", nopermInfo,
		"DBSIZE", "NOPERM this user has no permissions to run the 'dbsize' command", "UNLINK", nopermUnlink)
	m = press(t, m, "d", "y")
	out := screen(m)
	for _, want := range []string{"Version: -", "Keys:    -", "Clients: -"} {
		if !strings.Contains(out, want) {
			t.Errorf("screen lacks %q:\n%s", want, out)
		}
	}
	all, m := flashesOver(t, m, c)
	for _, want := range []string{"INFO not allowed", "DBSIZE not allowed", "UNLINK not allowed"} {
		if n := strings.Count(all, want); n != 1 {
			t.Errorf("%q flashed %d times in\n%s", want, n, all)
		}
	}
	m = c.fireWait(t, m, 5*time.Second) // later refreshes send neither, and nothing is stale
	if autoCount(f, "INFO") != 1 || autoCount(f, "DBSIZE") != 1 || strings.Contains(screen(m), "stale") {
		t.Errorf("INFO %d, DBSIZE %d sent", autoCount(f, "INFO"), autoCount(f, "DBSIZE"))
	}
	if hint, _ := bars(m); strings.Contains(hint, "delete") {
		t.Errorf("hint bar = %q", hint)
	}
}

func slicesContainsRefused(f *executor.Fake) bool {
	for _, r := range f.Records() {
		if r.Refused() {
			return true
		}
	}
	return false
}

// CAP-1: COMMAND DOCS is not served (Redis before 7.0 says "unknown
// subcommand"): Tab completes from the built-in names. This is the one feature
// with no flash (a choice: Redis 6 is supported and would flash on every start
// for something it never had), and it is not asked again.
func TestCAP1_CommandDocsRefusedFallsBackToBuiltInNamesWithoutAFlash(t *testing.T) {
	m, f, c := startDenied(t, &db{Names: numbered(1)}, "COMMAND", "ERR unknown subcommand 'docs'. Try COMMAND HELP.")
	m = press(t, m, ":", "z", "a", "d", "tab")
	if hint := hintOf(m); hint != " :ZADD█" {
		t.Errorf("completion = %q, want the built-in ZADD", hint)
	}
	m = press(t, m, "esc", ":", "z", "r", "e", "tab")
	if hint := hintOf(m); hint != " :ZREM█" && !strings.HasPrefix(hint, " :ZRE") {
		t.Errorf("completion = %q", hint)
	}
	all, _ := flashesOver(t, m, c)
	if strings.Contains(all, "COMMAND") || strings.Contains(all, "not available") {
		t.Errorf("a refused COMMAND DOCS must not flash: %s", all)
	}
	n := 0
	for _, r := range f.Records() {
		if strings.HasPrefix(r.Display(), "COMMAND DOCS") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("COMMAND DOCS was sent %d times, want once", n)
	}
}

// CAP-1: TYPE is not served: the rows show "?", TYPE is not sent again, and
// there is one flash.
func TestCAP1_TypeDeniedShowsQuestionMarksAndIsNotResent(t *testing.T) {
	m, f, c := startDenied(t, &db{Names: numbered(3)}, "TYPE", "ERR unknown command 'TYPE'")
	if row := rowWith(screen(m), "key:00001"); !strings.Contains(row, "?") {
		t.Errorf("row = %q, want ? for the unknown type", row)
	}
	n := len(f.Records())
	m = press(t, m, "ctrl+r")
	for _, cmd := range cmdsAfter(f, n) {
		if strings.HasPrefix(cmd, "TYPE ") {
			t.Errorf("TYPE was sent again: %s", cmd)
		}
	}
	if all, _ := flashesOver(t, m, c); strings.Count(all, "TYPE not available on this instance; key types show ?") != 1 {
		t.Errorf("flashes:\n%s", all)
	}
}

// S1: only the record that CAUSED the first refusal is covered by its capability
// flash. A later refused write of the same feature (a dialog opened before the
// refusal was known) says so itself, so it is never silent.
func TestCAP2_ASecondRefusedWriteIsNotSilent(t *testing.T) {
	m, f, c := startKeysClock(t, writeDB())
	denied(f, "UNLINK", nopermUnlink)
	m = wide(t, m)
	m = press(t, m, "d") // the dialog opens while UNLINK is still thought to work
	f.Do(context.Background(), executor.Cmd{Args: []any{"UNLINK", "elsewhere"}, Auto: true})
	m = resizeTo(t, m, 201, 30) // any message: the registry learns of the refusal
	m = press(t, m, "y")
	all, _ := flashesOver(t, m, c)
	if n := strings.Count(all, "NOPERM: UNLINK not allowed for this user; d hidden"); n != 1 {
		t.Errorf("the capability flash was shown %d times:\n%s", n, all)
	}
	if !strings.Contains(all, "✗ NOPERM this user has no permissions to run the 'unlink' command") {
		t.Errorf("the refused write is silent:\n%s", all)
	}
}

// S1: the add-key chooser says why a type cannot be created once its command
// is refused, instead of walking the user to a dialog that fails.
func TestCAP4_ChoosingATypeWhoseCommandIsRefusedSaysWhy(t *testing.T) {
	m, f, c := startKeysClock(t, writeDB())
	denied(f, "HSET", "ERR unknown command 'HSET'")
	m = wide(t, m)
	f.Do(context.Background(), executor.Cmd{Args: []any{"HSET", "x", "f", "v"}, Auto: true})
	m = resizeTo(t, m, 201, 30)
	m = press(t, m, "a", "n", "e", "w", "enter", "j", "enter") // name, then the second type: hash
	if dialogLines(m) != nil || strings.Contains(screen(m), "hash field") {
		t.Fatalf("the wizard went on to a refused type:\n%s", screen(m))
	}
	all, _ := flashesOver(t, m, c)
	if !strings.Contains(all, "a: HSET unavailable here: ERR unknown command 'HSET'") {
		t.Errorf("no reason shown:\n%s", all)
	}
}

// S2: with the size unknown, an empty window must still ask whether the key is
// gone (EXISTS); it vanished between TYPE and GETRANGE.
func TestCAP6_UnknownSizeAndAnEmptyReadChecksThatTheKeyIsGone(t *testing.T) {
	m, f, c := startKeysClock(t, stringDB("hello"))
	denied(f, "STRLEN", "ERR unknown command 'STRLEN'")
	f.ScriptFunc("GETRANGE", func(args []any) executor.Reply { return executor.Reply{Value: ""} })
	f.Script("EXISTS", executor.Reply{Value: int64(0)}, 0)
	m = wide(t, m)
	m = press(t, m, "enter")
	all, m := flashesOver(t, m, c)
	if !strings.Contains(all, "key k no longer exists") {
		t.Errorf("a vanished key opened as an empty string:\n%s\n%s", all, screen(m))
	}
}

// S3: a TYPE the server refuses is an unknown type, never "the key does not exist".
func TestCAP1_ExactFilterWithTypeRefusedDoesNotClaimTheKeyIsMissing(t *testing.T) {
	m, f, c := startKeysClock(t, filterDB())
	denied(f, "TYPE", "ERR unknown command 'TYPE'")
	m = wide(t, m)
	m = press(t, m, "/", "u", "s", "e", "r", "enter")
	all, _ := flashesOver(t, m, c)
	if strings.Contains(all, "does not exist") {
		t.Errorf("a refused TYPE was read as a missing key:\n%s", all)
	}
	if rowWith(screen(m), "user:1") == "" {
		t.Errorf("the filter still lists the keys:\n%s", screen(m))
	}
}

// N4: a refusal of a command the user typed at the `:` prompt says nothing
// about what tardis needs: `:SCAN 0` refused must not end the session, and a
// refused `:STRLEN` must not turn the sizes off. (Raw writes are the guard's
// business, ticket 19; the rule is the same for them: Cmd.Raw is never denied.)
func TestCAP1_ARefusedRawCommandDoesNotMarkFeatures(t *testing.T) {
	m, f, c := startKeysClock(t, stringDB("hello"))
	denied(f, "SCAN", "NOPERM this user has no permissions to run the 'scan' command")
	denied(f, "STRLEN", "ERR unknown command 'STRLEN'")
	m = wide(t, m)
	m = rawRun(t, m, "SCAN 0")
	m = rawRun(t, m, "STRLEN k")
	m = press(t, m, "esc")
	if strings.Contains(screen(m), "Press any key") {
		t.Fatalf("a refused raw SCAN ended the session:\n%s", screen(m))
	}
	if all, _ := flashesOver(t, m, c); strings.Contains(all, "not allowed") || strings.Contains(all, "not available") {
		t.Errorf("a raw refusal flashed a capability:\n%s", all)
	}
	f.Script("STRLEN", executor.Reply{Value: int64(5)}, 0)
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "STRLEN 5") {
		t.Errorf("the size is off after a raw refusal: %q", top)
	}
}
