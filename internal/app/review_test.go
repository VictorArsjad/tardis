package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// typeRename opens the rename prompt, types name and presses Enter: the RENAMENX
// dialog is open afterwards.
func typeRename(t *testing.T, m tea.Model, name string) tea.Model {
	t.Helper()
	m = press(t, m, "r")
	m = press(t, m, strings.Split(name, "")...)
	return press(t, m, "enter")
}

// A dialog that a reply opens (the RENAME overwrite) ignores y for 300 ms, so
// a y typed for the first dialog and repeated cannot confirm the second.
func TestEDIT7_AYPressedTwiceDoesNotConfirmTheOverwrite(t *testing.T) {
	m, f, c := startKeysClock(t, writeDB())
	m = typeRename(t, m, "session:9")
	m = press(t, m, "y", "y")
	if w := writesAfter(f, 0); !slices.Equal(w, []string{"RENAMENX user:1042 session:9"}) {
		t.Fatalf("a second y sent %v", w)
	}
	if !hasDialog(m) {
		t.Fatalf("the overwrite dialog is gone:\n%s", screen(m))
	}
	c.now = c.now.Add(299 * time.Millisecond)
	m = press(t, m, "y")
	if w := writesAfter(f, 0); len(w) != 1 {
		t.Fatalf("y at 299 ms sent %v", w)
	}
	c.now = c.now.Add(time.Millisecond)
	press(t, m, "y")
	if w := writesAfter(f, 0); !slices.Equal(w, []string{"RENAMENX user:1042 session:9", "RENAME user:1042 session:9"}) {
		t.Errorf("y at 300 ms sent %v", w)
	}
}

func TestEDIT7_TheGracePeriodDoesNotDelayCancel(t *testing.T) {
	m, f, _ := startKeysClock(t, writeDB())
	m = typeRename(t, m, "session:9")
	m = press(t, m, "y", "n")
	if hasDialog(m) || len(writesAfter(f, 0)) != 1 {
		t.Errorf("n inside the grace period: dialog %v, sent %v", hasDialog(m), writesAfter(f, 0))
	}
}

// While a confirmed write is in flight, the write keys do nothing.
func TestEDIT1_WriteKeysAreIgnoredWhileAWriteIsInFlight(t *testing.T) {
	m, f := startKeys(t, writeDB())
	m = press(t, m, "p")
	m, cmd := pressCmd(m, "y")
	m = press(t, m, "d", "p", "t", "r")
	if hasDialog(m) || strings.Contains(screen(m), "TTL seconds for") || strings.Contains(screen(m), "rename user") {
		t.Fatalf("a write key acted while the write was in flight:\n%s", screen(m))
	}
	m, _ = run(t, m, cmd())
	m = press(t, m, "d")
	if !hasDialog(m) {
		t.Errorf("d does nothing after the reply:\n%s", screen(m))
	}
	if w := writesAfter(f, 0); !slices.Equal(w, []string{"PERSIST user:1042"}) {
		t.Errorf("sent %v", w)
	}
}

// A reply never replaces an overlay the user opened meanwhile.
func TestEDIT7_ARenamenxReplyDoesNotReplaceAnOpenOverlay(t *testing.T) {
	m, f := startKeys(t, writeDB())
	m = typeRename(t, m, "session:9")
	m, cmd := pressCmd(m, "y")
	m = press(t, m, "?")
	m, _ = run(t, m, cmd())
	s := screen(m)
	if hasDialog(m) || !strings.Contains(s, "Help: keys list") {
		t.Errorf("the help modal was replaced:\n%s", s)
	}
	if !strings.Contains(s, "session:9 already exists, nothing was renamed") {
		t.Errorf("the 0 reply is not flashed:\n%s", s)
	}
	if w := writesAfter(f, 0); len(w) != 1 {
		t.Errorf("sent %v", w)
	}
}

// RENAMENX answers 0 or 1; anything else is an error and changes nothing.
func TestEDIT7_AnUnexpectedRenamenxReplyIsAnError(t *testing.T) {
	for _, c := range []struct {
		reply any
		text  string
	}{{"OK", "RENAMENX: unexpected reply OK"}, {int64(2), "RENAMENX: unexpected reply 2"}} {
		m, f := startKeys(t, writeDB())
		f.Script("RENAMENX", executor.Reply{Value: c.reply}, 0)
		m = typeRename(t, m, "user:2000")
		m = press(t, m, "y")
		if hasDialog(m) || !strings.Contains(screen(m), c.text) || !strings.Contains(bodyText(m), "user:1042") {
			t.Errorf("reply %v: dialog %v\n%s", c.reply, hasDialog(m), screen(m))
		}
		if w := writesAfter(f, 0); len(w) != 1 {
			t.Errorf("reply %v: sent %v", c.reply, w)
		}
	}
}

// The follow-up read of a write belongs to the database it was sent in: after a
// `:db` its reply is dropped (as the header's is).
func TestEDIT11_AReplyFromBeforeADBSwitchIsDropped(t *testing.T) {
	m, f := startKeys(t, writeDB())
	selectOK(f)
	reads := 0
	f.ScriptFunc("TTL", func(args []any) executor.Reply {
		if args[1] == "user:1042" {
			if reads++; reads == 1 {
				return executor.Reply{Value: int64(90)} // the read the write started
			}
		}
		return executor.Reply{Value: int64(45)}
	})
	m = press(t, m, "t", "9", "0", "enter")
	m, cmd := pressCmd(m, "y")
	m, cmd = m.Update(cmd()) // the write is in: the follow-up reads start
	stale := msgsOf(cmd)     // and their replies are held back
	m = press(t, m, ":", "d", "b", " ", "1", "enter")
	for _, s := range stale {
		m, _ = m.Update(s)
	}
	if s := bodyText(m); strings.Contains(s, "1m30s") || !strings.Contains(s, "45s") {
		t.Errorf("a reply from db0 reached the db1 list:\n%s", s)
	}
}

func TestEDIT1_TheKeyNameIsSentAsTheRawBytes(t *testing.T) {
	m, f := startKeys(t, &db{Names: []string{"bin\xff"}})
	press(t, m, "d", "y")
	var got []string
	for _, r := range f.Records() {
		if strings.HasPrefix(r.Display(), "UNLINK") {
			got = append(got, r.Full())
		}
	}
	if !slices.Equal(got, []string{"UNLINK bin\xff"}) {
		t.Errorf("sent %q, want the raw 0xff byte", got)
	}
}

// The dialog tells a raw byte from the text that looks like its escape, and
// shows where an argument has a space in it.
func TestEDIT1_TheDialogDisambiguatesWhatTheKeyNameHolds(t *testing.T) {
	for _, c := range []struct{ name, want string }{
		{"bin\xff", `UNLINK bin\xff ?  [y/N]`},
		{`bin\xff`, `UNLINK bin\\xff ?  [y/N]`},
		{"a b", `UNLINK "a b" ?  [y/N]`},
		{`say "hi" x`, `UNLINK "say \"hi\" x" ?  [y/N]`},
	} {
		m, _ := startKeys(t, &db{Names: []string{c.name}})
		m = press(t, m, "d")
		if lines := dialogLines(m); !slices.Contains(lines, c.want) {
			t.Errorf("name %q: dialog = %q, want %q", c.name, lines, c.want)
		}
	}
}

// A reply never opens a dialog over a prompt the user is typing in.
func TestEDIT7_ARenamenxReplyDoesNotOpenADialogOverAPrompt(t *testing.T) {
	m, _ := startKeys(t, writeDB())
	m = typeRename(t, m, "session:9")
	m, cmd := pressCmd(m, "y")
	m = press(t, m, ":", "d")
	m, _ = run(t, m, cmd())
	if hasDialog(m) || !strings.Contains(screen(m), ":d█") {
		t.Errorf("the dialog took the keys of the prompt:\n%s", screen(m))
	}
}
