package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// writeDB is three keys: user:1042 (a hash with a TTL), session:9 and queue.
func writeDB() *db {
	return &db{
		Names:  []string{"user:1042", "session:9", "queue"},
		Hashes: map[string][]testkit.Field{"user:1042": {{Name: "name", Value: "ada"}, {Name: "plan", Value: "pro"}}},
		TTLs:   map[string]int64{"user:1042": 45},
	}
}

// dialogLines is the text inside the Confirm write box, one entry per row,
// trimmed; nil when no such box is on screen.
func dialogLines(m tea.Model) []string {
	var out []string
	in := false
	for _, l := range strings.Split(screen(m), "\n") {
		switch {
		case strings.Contains(l, "┌─ Confirm write"):
			in = true
		case in && strings.Contains(l, "└"):
			return out
		case in:
			// The keys list is drawn on both sides of the box: its border, the
			// box's left border, the content, the box's right border, its border.
			if parts := strings.Split(l, "│"); len(parts) >= 5 {
				out = append(out, strings.TrimSpace(parts[2]))
			}
		}
	}
	return out
}

// bodyText is the framed body only: the command bar below it names the keys a
// write touched.
func bodyText(m tea.Model) string { return strings.Join(bodyLines(m), "\n") }

func hasDialog(m tea.Model) bool { return strings.Contains(screen(m), "Confirm write") }

// writes are the user commands sent after record n that change data.
func writesAfter(f *executor.Fake, n int) []string {
	var out []string
	for _, c := range cmdsAfter(f, n) {
		if w, _, _ := strings.Cut(c, " "); slices.Contains([]string{"UNLINK", "EXPIRE", "PERSIST", "RENAME", "RENAMENX"}, w) {
			out = append(out, c)
		}
	}
	return out
}

func TestEDIT1_AC12_TheDialogShowsTheExactCommandAndYSendsIt(t *testing.T) {
	m, f := startKeys(t, writeDB())
	n := len(f.Records())
	m = press(t, m, "d")
	if got := writesAfter(f, n); len(got) != 0 {
		t.Fatalf("the dialog opened but %v was already sent", got)
	}
	lines := dialogLines(m)
	if !slices.Contains(lines, "UNLINK user:1042 ?  [y/N]") {
		t.Fatalf("no command line in the dialog %q:\n%s", lines, screen(m))
	}
	if !slices.Contains(lines, "y confirm   n / Esc cancel") {
		t.Errorf("no footer in the dialog %q", lines)
	}
	m = press(t, m, "y")
	sent := writesAfter(f, n)
	if len(sent) != 1 || sent[0]+" ?  [y/N]" != "UNLINK user:1042 ?  [y/N]" {
		t.Errorf("sent %v, but the dialog showed UNLINK user:1042", sent)
	}
	if hasDialog(m) {
		t.Errorf("the dialog stays after y:\n%s", screen(m))
	}
}

func TestEDIT1_AC12_NEnterAndEscCancelAndSendNothing(t *testing.T) {
	for _, key := range []string{"n", "enter", "esc"} {
		t.Run(key, func(t *testing.T) {
			m, f := startKeys(t, writeDB())
			n := len(f.Records())
			m = press(t, m, "d", key)
			if hasDialog(m) {
				t.Errorf("the dialog stays after %s:\n%s", key, screen(m))
			}
			if got := cmdsAfter(f, n); len(got) != 0 {
				t.Errorf("cancelling sent %v", got)
			}
			if !strings.Contains(screen(m), "user:1042") {
				t.Errorf("the key is gone after a cancel:\n%s", screen(m))
			}
		})
	}
}

func TestEDIT1_AC12_OtherKeysLeaveTheDialogOpen(t *testing.T) {
	m, f := startKeys(t, writeDB())
	n := len(f.Records())
	m = press(t, m, "d", "j", "x", "Y", "d")
	if !hasDialog(m) || len(writesAfter(f, n)) != 0 {
		t.Errorf("dialog open = %v, sent %v", hasDialog(m), cmdsAfter(f, n))
	}
}

func TestEDIT1_TheHeaderDoesNotRefreshWhileTheDialogIsOpen(t *testing.T) {
	m, f, c := startKeysClock(t, writeDB())
	m = press(t, m, "d")
	n := len(f.Records())
	m = c.fire(t, m, 5_000_000_000)
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("the header refreshed under the dialog: %v", got)
	}
	_ = m
}

func TestEDIT2_DUnlinksTheSelectedKeyAndTheRowGoes(t *testing.T) {
	m, f := startKeys(t, writeDB())
	m = press(t, m, "j") // session:9
	n := len(f.Records())
	m = press(t, m, "d")
	if lines := dialogLines(m); !slices.Contains(lines, "UNLINK session:9 ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	m = press(t, m, "y")
	if got := cmdsAfter(f, n); !slices.Equal(got, []string{"UNLINK session:9", "INFO", "DBSIZE"}) {
		t.Errorf("trace = %v", got)
	}
	if s := bodyText(m); strings.Contains(s, "session:9") || !strings.Contains(s, "user:1042") || !strings.Contains(s, "queue") {
		t.Errorf("rows after the delete:\n%s", s)
	}
	n = len(f.Records())
	press(t, m, "enter") // the selection stayed at the same index: it is queue now
	if got := cmdsAfter(f, n); len(got) == 0 || got[0] != "TYPE queue" {
		t.Errorf("Enter after the delete sent %v, want it to open queue", got)
	}
}

func TestEDIT2_DeletingTheLastRowMovesTheSelectionUp(t *testing.T) {
	m, f := startKeys(t, writeDB())
	m = press(t, m, "G", "d", "y")
	n := len(f.Records())
	press(t, m, "enter")
	if got := cmdsAfter(f, n); len(got) == 0 || got[0] != "TYPE session:9" {
		t.Errorf("Enter sent %v, want session:9", got)
	}
}

func TestEDIT2_DIsNotBoundInTheValuePane(t *testing.T) {
	m, _ := startKeys(t, writeDB())
	m = press(t, m, "j", "enter", "d") // session:9, a string: d is element delete (hash, ticket 16), which a string has none of
	if hasDialog(m) {
		t.Errorf("d opened a dialog in the value pane of a string:\n%s", screen(m))
	}
}

func TestEDIT6_TAsksForSecondsThenConfirmsExpire(t *testing.T) {
	m, f := startKeys(t, writeDB())
	m = press(t, m, "t")
	if !strings.Contains(screen(m), "TTL seconds for user:1042: █") {
		t.Fatalf("no prompt:\n%s", screen(m))
	}
	n := len(f.Records())
	m = press(t, m, "9", "0", "enter")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("the prompt sent %v", got)
	}
	if lines := dialogLines(m); !slices.Contains(lines, "EXPIRE user:1042 90 ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	m = press(t, m, "y")
	if got := cmdsAfter(f, n); !slices.Equal(got, []string{"EXPIRE user:1042 90", "INFO", "DBSIZE", "TTL user:1042"}) {
		t.Errorf("trace = %v", got)
	}
	if s := screen(m); !strings.Contains(s, "user:1042") || !strings.Contains(s, "1m30s") {
		t.Errorf("the row does not show the new TTL:\n%s", s)
	}
}

func TestEDIT6_EmptyOrMinusOneInputPersists(t *testing.T) {
	for _, in := range [][]string{{}, {"-", "1"}, {" "}} {
		m, f := startKeys(t, writeDB())
		m = press(t, m, "t")
		m = press(t, m, in...)
		m = press(t, m, "enter")
		if lines := dialogLines(m); !slices.Contains(lines, "PERSIST user:1042 ?  [y/N]") {
			t.Errorf("input %q: dialog = %q", in, lines)
			continue
		}
		n := len(f.Records())
		press(t, m, "y")
		if got := cmdsAfter(f, n); len(got) == 0 || got[0] != "PERSIST user:1042" {
			t.Errorf("input %q: sent %v", in, got)
		}
	}
}

func TestEDIT6_AnythingElseIsAnErrorAndShowsNoDialog(t *testing.T) {
	for _, in := range []string{"0", "-5", "abc", "1.5", "10s", "99999999999999999999"} {
		m, f := startKeys(t, writeDB())
		m = press(t, m, "t")
		m = press(t, m, strings.Split(in, "")...)
		n := len(f.Records())
		m = press(t, m, "enter")
		if hasDialog(m) || len(cmdsAfter(f, n)) != 0 {
			t.Errorf("input %q: dialog %v, sent %v", in, hasDialog(m), cmdsAfter(f, n))
		}
		if !strings.Contains(screen(m), "TTL must be whole seconds, 1 or more") {
			t.Errorf("input %q: no error flash:\n%s", in, screen(m))
		}
	}
}

func TestEDIT6_EscInThePromptCancels(t *testing.T) {
	m, f := startKeys(t, writeDB())
	m = press(t, m, "t", "5", "esc")
	n := len(f.Records())
	if strings.Contains(screen(m), "TTL seconds for") || hasDialog(m) {
		t.Errorf("the prompt stays:\n%s", screen(m))
	}
	press(t, m, "j")
	if len(cmdsAfter(f, n)) != 0 {
		t.Error("j sent something")
	}
}

func TestEDIT6_PPersistsDirectlyAfterTheDialog(t *testing.T) {
	m, f := startKeys(t, writeDB())
	n := len(f.Records())
	m = press(t, m, "p")
	if lines := dialogLines(m); !slices.Contains(lines, "PERSIST user:1042 ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	m = press(t, m, "y")
	if got := cmdsAfter(f, n); !slices.Equal(got, []string{"PERSIST user:1042", "INFO", "DBSIZE", "TTL user:1042"}) {
		t.Errorf("trace = %v", got)
	}
	if s := screen(m); !strings.Contains(s, "-1 (none)") {
		t.Errorf("the row still shows a TTL:\n%s", s)
	}
}

func TestEDIT7_RAsksForTheNewNameThenConfirmsRenamenx(t *testing.T) {
	m, f := startKeys(t, writeDB())
	m = press(t, m, "r")
	if !strings.Contains(screen(m), "rename user:1042 to: █") {
		t.Fatalf("no prompt:\n%s", screen(m))
	}
	m = press(t, m, strings.Split("user:2000", "")...)
	m = press(t, m, "enter")
	if lines := dialogLines(m); !slices.Contains(lines, "RENAMENX user:1042 user:2000 ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	want := []string{"RENAMENX user:1042 user:2000", "INFO", "DBSIZE", "TYPE user:2000", "TTL user:2000"}
	if got := cmdsAfter(f, n); !slices.Equal(got, want) {
		t.Errorf("trace = %v, want %v", got, want)
	}
	s := bodyText(m)
	if strings.Contains(s, "user:1042") || !strings.Contains(s, "user:2000") {
		t.Errorf("the row is not renamed:\n%s", s)
	}
	if hasDialog(m) {
		t.Errorf("a second dialog after a successful RENAMENX:\n%s", s)
	}
}

func TestEDIT7_AnExistingTargetOffersRenameWithADataLossWarning(t *testing.T) {
	m, f, c := startKeysClock(t, writeDB())
	m = press(t, m, "r")
	m = press(t, m, strings.Split("session:9", "")...)
	m = press(t, m, "enter", "y")
	lines := dialogLines(m)
	if !slices.Contains(lines, "RENAME user:1042 session:9 ?  [y/N]") || !slices.Contains(lines, "session:9 exists and will be overwritten (data loss)") {
		t.Fatalf("second dialog = %q\n%s", lines, screen(m))
	}
	if w := writesAfter(f, 0); !slices.Equal(w, []string{"RENAMENX user:1042 session:9"}) {
		t.Errorf("sent so far: %v", w)
	}
	c.now = c.now.Add(time.Second) // the dialog ignores y for its first 300 ms
	m = press(t, m, "y")
	if w := writesAfter(f, 0); !slices.Equal(w, []string{"RENAMENX user:1042 session:9", "RENAME user:1042 session:9"}) {
		t.Errorf("sent: %v", w)
	}
	s := bodyText(m)
	if strings.Contains(s, "user:1042") || strings.Count(s, "session:9") != 1 {
		t.Errorf("rows after the overwrite (one session:9, no user:1042):\n%s", s)
	}
}

func TestEDIT7_DecliningTheOverwriteSendsNoRename(t *testing.T) {
	for _, key := range []string{"n", "esc", "enter"} {
		m, f := startKeys(t, writeDB())
		m = press(t, m, "r")
		m = press(t, m, strings.Split("session:9", "")...)
		m = press(t, m, "enter", "y", key)
		if w := writesAfter(f, 0); !slices.Equal(w, []string{"RENAMENX user:1042 session:9"}) {
			t.Errorf("%s: sent %v", key, w)
		}
		if hasDialog(m) || !strings.Contains(screen(m), "user:1042") {
			t.Errorf("%s: screen:\n%s", key, screen(m))
		}
	}
}

func TestEDIT7_AnEmptyOrUnchangedNameIsAnErrorAndShowsNoDialog(t *testing.T) {
	for _, c := range []struct{ in, flash string }{
		{"", "new name is empty"},
		{"user:1042", "new name is the same as the old one"},
	} {
		m, f := startKeys(t, writeDB())
		n := len(f.Records())
		m = press(t, m, "r")
		m = press(t, m, strings.Split(c.in, "")...)
		m = press(t, m, "enter")
		if hasDialog(m) || len(cmdsAfter(f, n)) != 0 || !strings.Contains(screen(m), c.flash) {
			t.Errorf("input %q: dialog %v, sent %v:\n%s", c.in, hasDialog(m), cmdsAfter(f, n), screen(m))
		}
	}
}

func TestEDIT7_RenameOfAGoneKeyShowsRedisError(t *testing.T) {
	d := writeDB()
	m, f := startKeys(t, d)
	d.Names = d.Names[1:] // user:1042 vanished behind tardis's back
	m = press(t, m, "r")
	m = press(t, m, strings.Split("x", "")...)
	m = press(t, m, "enter", "y")
	if !strings.Contains(screen(m), "ERR no such key") {
		t.Errorf("no error flash:\n%s", screen(m))
	}
	if w := writesAfter(f, 0); !slices.Equal(w, []string{"RENAMENX user:1042 x"}) {
		t.Errorf("sent %v", w)
	}
}

func TestEDIT8_YCopiesTheRawKeyNameWithoutADialog(t *testing.T) {
	m, f := startKeys(t, &db{Names: []string{"a b\x00\xff"}})
	n := len(f.Records())
	m, cmd := pressCmd(m, "y")
	if got, ok := clipboardOf(t, cmd); !ok || got != "a b\x00\xff" {
		t.Errorf("copied %q (%v), want the raw name", got, ok)
	}
	if hasDialog(m) || !strings.Contains(screen(m), "copied") {
		t.Errorf("screen:\n%s", screen(m))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("copying sent %v", got)
	}
}

func TestEDIT8_YRefusesAKeyNameOSC52CannotCarry(t *testing.T) {
	name := strings.Repeat("k", 74_001)
	m, _ := startKeys(t, &db{Names: []string{name}})
	m, cmd := pressCmd(m, "y")
	if _, ok := clipboardOf(t, cmd); ok {
		t.Error("copied a key name over the cap")
	}
	if !strings.Contains(screen(m), "key name too long to copy (74001 bytes)") {
		t.Errorf("no warning:\n%s", screen(m))
	}
	m, cmd = pressCmd(startKeysWith(t, strings.Repeat("k", 74_000)), "y")
	if got, ok := clipboardOf(t, cmd); !ok || len(got) != 74_000 {
		t.Errorf("a name of exactly the cap must copy (%v)", ok)
	}
	_ = m
}

func startKeysWith(t *testing.T, name string) tea.Model {
	m, _ := startKeys(t, &db{Names: []string{name}})
	return m
}

func TestEDIT_TheKeysActInTheValuePaneOnTheOpenKey(t *testing.T) {
	// t, p, r and y act on the open key, from the value pane.
	m, f := startKeys(t, writeDB())
	m = press(t, m, "enter", "p")
	if lines := dialogLines(m); !slices.Contains(lines, "PERSIST user:1042 ?  [y/N]") {
		t.Fatalf("dialog = %q\n%s", lines, screen(m))
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := cmdsAfter(f, n); len(got) == 0 || got[0] != "PERSIST user:1042" {
		t.Errorf("sent %v", got)
	}
	if !strings.Contains(screen(m), "hash  HLEN 2  TTL -1 (none)") { // the hash pane title
		t.Errorf("the value pane title keeps the old TTL:\n%s", screen(m))
	}
	m = press(t, m, "t", "7", "enter")
	if lines := dialogLines(m); !slices.Contains(lines, "EXPIRE user:1042 7 ?  [y/N]") {
		t.Errorf("t in the value pane: dialog = %q", lines)
	}
	m = press(t, m, "n")
	m, cmd := pressCmd(m, "y")
	if got, ok := clipboardOf(t, cmd); !ok || got != "user:1042" {
		t.Errorf("y in the value pane copied %q (%v)", got, ok)
	}
	_ = m
}

func TestEDIT2_UnlinkFromTheValuePaneIsNotPossibleButRenameRetitlesIt(t *testing.T) {
	m, _ := startKeys(t, writeDB())
	m = press(t, m, "enter", "r")
	m = press(t, m, strings.Split("renamed", "")...)
	m = press(t, m, "enter", "y")
	if s := screen(m); !strings.Contains(s, "renamed  hash  HLEN 2") || strings.Contains(s, "user:1042  hash") {
		t.Errorf("the value pane title is not updated:\n%s", s)
	}
}

func TestEDIT11_AWriteRefreshesTheHeaderNowNotAtTheTick(t *testing.T) {
	m, f, c := startKeysClock(t, writeDB())
	n := len(f.Records())
	m = press(t, m, "p", "y")
	if got := cmdsAfter(f, n); !slices.Contains(got, "INFO") || !slices.Contains(got, "DBSIZE") {
		t.Errorf("no header refresh after the write: %v", got)
	}
	_, _ = m, c
}

func TestEDIT11_ACancelledWriteRefreshesNothing(t *testing.T) {
	m, f := startKeys(t, writeDB())
	n := len(f.Records())
	press(t, m, "p", "n")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT11_AFailedWriteDoesNotChangeTheRow(t *testing.T) {
	m, f := startKeys(t, writeDB())
	f.ScriptFunc("PERSIST", func([]any) executor.Reply { return executor.Reply{Err: errors.New("ERR boom")} })
	n := len(f.Records())
	m = press(t, m, "p", "y")
	if got := cmdsAfter(f, n); !slices.Equal(got, []string{"PERSIST user:1042"}) {
		t.Errorf("trace = %v", got)
	}
	s := screen(m)
	if !strings.Contains(s, "ERR boom") || !strings.Contains(s, "45s") {
		t.Errorf("screen:\n%s", s)
	}
}

func TestREAD5_AReadonlyReplicaErrorIsAFlash(t *testing.T) {
	m, f := startKeys(t, writeDB())
	f.ScriptFunc("UNLINK", func([]any) executor.Reply {
		return executor.Reply{Err: errors.New("READONLY You can't write against a read only replica.")}
	})
	m = press(t, m, "d", "y")
	s := screen(m)
	if !strings.Contains(s, "READONLY: this is a read-only replica") || !strings.Contains(s, "user:1042") {
		t.Errorf("screen:\n%s", s)
	}
}

func TestEDIT1_TheCommandBarAndLogShowTheWrite(t *testing.T) {
	m, _ := startKeys(t, writeDB())
	m = press(t, m, "d", "y")
	lines := strings.Split(screen(m), "\n")
	if got := lines[len(lines)-1]; !strings.Contains(got, "UNLINK user:1042   ✓") {
		t.Errorf("command bar = %q", got)
	}
}

func TestEDIT1_TheDialogEscapesTheKeyNameAndKeepsTheLongCommandVisible(t *testing.T) {
	name := "a\x1b[2Jb" + strings.Repeat("x", 100)
	m, f := startKeys(t, &db{Names: []string{name}})
	m = press(t, m, "d")
	joined := strings.Join(dialogLines(m), "")
	if strings.Contains(screen(m), "\x1b") || !strings.Contains(joined, `a\x1b[2Jb`) {
		t.Errorf("name not escaped: %q", joined)
	}
	// wrapped over rows, the whole command is there
	if got := strings.Count(strings.ReplaceAll(joined, `\x1b`, ""), "x"); got != 100 {
		t.Errorf("%d of 100 x visible", got)
	}
	n := len(f.Records())
	press(t, m, "y")
	if got := writesAfter(f, n); len(got) != 1 || !strings.HasSuffix(got[0], strings.Repeat("x", 100)) {
		t.Errorf("sent %v", got)
	}
}

// t p r y act on the open key in the hash and set panes too (ticket 11's
// table panes). d is element delete there: HDEL on a hash (ticket 16), SREM on
// a set (ticket 17).
func TestEDIT_TheKeyActionsActInTheHashAndSetPanes(t *testing.T) {
	d := &db{
		Names:  []string{"h", "s"},
		Hashes: map[string][]testkit.Field{"h": {{Name: "f", Value: "v"}}},
		Sets:   map[string][]string{"s": {"a", "b"}},
	}
	for _, key := range []string{"h", "s"} {
		m, f := startKeys(t, d)
		if key == "s" {
			m = press(t, m, "j")
		}
		m = press(t, m, "enter")
		dialog := dialogLines(press(t, m, "d"))
		if key == "h" && !slices.Contains(dialog, "HDEL h f ?  [y/N]") || key == "s" && !slices.Contains(dialog, "SREM s a ?  [y/N]") {
			t.Errorf("%s: d gave the dialog %q", key, dialog)
		}
		for act, want := range map[string]string{"p": "PERSIST " + key, "t": "", "r": ""} {
			mm := press(t, m, act)
			if act == "p" && !slices.Contains(dialogLines(mm), want+" ?  [y/N]") {
				t.Errorf("%s: p dialog = %q", key, dialogLines(mm))
			}
			if act == "t" && !strings.Contains(screen(mm), "TTL seconds for "+key+": █") || act == "r" && !strings.Contains(screen(mm), "rename "+key+" to: █") {
				t.Errorf("%s: %s prompt missing:\n%s", key, act, screen(mm))
			}
		}
		_, cmd := pressCmd(m, "y")
		if got, ok := clipboardOf(t, cmd); !ok || got != key {
			t.Errorf("%s: y copied %q (%v)", key, got, ok)
		}
		_ = f
	}
}
