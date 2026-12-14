package app_test

import (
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

// Ticket 16: the editor, and the string and hash edits behind it.

// ctrlS is the editor's save key.
func ctrlS(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	m, _ = run(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	return m
}

// paste is a bracketed paste: the text arrives as one message.
func paste(t *testing.T, m tea.Model, text string) tea.Model {
	t.Helper()
	m, _ = run(t, m, tea.PasteMsg{Content: text})
	return m
}

// boxLines is the text inside the open overlay whose title starts with title,
// one entry per row with the box's borders and padding cut, trailing blanks
// trimmed; nil when there is no such box.
func boxLines(m tea.Model, title string) []string {
	var out []string
	from, to := -1, -1
	for _, l := range strings.Split(screen(m), "\n") {
		r := []rune(l)
		switch {
		case from < 0:
			if i := strings.Index(l, "┌─ "+title); i >= 0 {
				from = len([]rune(l[:i]))
				for j := from; j < len(r); j++ {
					if r[j] == '┐' {
						to = j
					}
				}
			}
		case strings.ContainsRune(l, '└'):
			return out
		case len(r) >= to:
			out = append(out, strings.TrimRight(string(r[from+2:to-1]), " "))
		}
	}
	return nil
}

func hasEditor(m tea.Model) bool { return strings.Contains(screen(m), "┌─ Edit ") }

// writesOf are the data-changing commands sent after record n.
func writesOf(f *executor.Fake, n int) []string {
	var out []string
	for _, c := range cmdsAfter(f, n) {
		if w, _, _ := strings.Cut(c, " "); slices.Contains([]string{"SET", "HSET", "HDEL", "UNLINK", "EXPIRE", "PERSIST", "RENAME", "RENAMENX", "LSET", "LREM", "RPUSH", "SADD", "SREM", "ZADD", "ZREM"}, w) {
			out = append(out, c)
		}
	}
	return out
}

// stepClock is a Clock that moves one second on every look: a dialog the
// editor opens ignores y for replyGrace, and these tests press y at once.
// The grace tests use the hand-driven clock instead.
type stepClock struct{ t time.Time }

func (c *stepClock) Now() time.Time {
	c.t = c.t.Add(time.Second)
	return c.t
}
func (*stepClock) Tick(time.Duration, func(time.Time) tea.Msg) tea.Cmd { return nil }

// openEdit is openAt on the stepping clock.
func openEdit(t *testing.T, d *db, w, h int) (tea.Model, *executor.Fake, []string) {
	t.Helper()
	f := executor.NewFake(t)
	testkit.GuardValueReads(t, f)
	installDB(f, d)
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: &stepClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}})
	m, _ = run(t, m, m.Init()())
	m = resizeTo(t, m, w, h)
	n := len(f.Records())
	m = press(t, m, "enter")
	return m, f, cmdsAfter(f, n)
}

func openEditor(t *testing.T, d *db, w, h int) (tea.Model, *executor.Fake) {
	t.Helper()
	m, f, _ := openEdit(t, d, w, h)
	return press(t, m, "e"), f
}

func TestEDIT4_EOnAStringOpensTheEditorWithTheValue(t *testing.T) {
	m, f := openEditor(t, stringDB("hello"), 80, 24)
	if !hasEditor(m) {
		t.Fatalf("no editor:\n%s", screen(m))
	}
	lines := boxLines(m, "Edit k (string)")
	if len(lines) == 0 || lines[0] != "hello" {
		t.Errorf("editor = %q\n%s", lines, screen(m))
	}
	if !slices.Contains(lines, "ctrl-s save   Esc cancel") {
		t.Errorf("no footer in %q", lines)
	}
	if got := writesOf(f, 0); len(got) != 0 {
		t.Errorf("opening the editor sent %v", got)
	}
}

func TestEDIT4_CtrlSOpensTheDialogWithSETKEEPTTLAndYSendsIt(t *testing.T) {
	d := stringDB("hello")
	m, f, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e")
	n := len(f.Records())
	m = press(t, m, " ", "w", "o", "r", "l", "d")
	m = ctrlS(t, m)
	if got := writesOf(f, n); len(got) != 0 {
		t.Fatalf("the dialog opened but %v was sent", got)
	}
	if lines := dialogLines(m); !slices.Contains(lines, `SET k "hello world" KEEPTTL ?  [y/N]`) {
		t.Fatalf("dialog = %q\n%s", lines, screen(m))
	}
	m = press(t, m, "y")
	if got := writesOf(f, n); !slices.Equal(got, []string{"SET k hello world KEEPTTL"}) {
		t.Errorf("sent %v", got)
	}
	if d.Values["k"] != "hello world" || d.TTLs["k"] != 3412 {
		t.Errorf("value %q, TTL %d: the write lost the TTL or the text", d.Values["k"], d.TTLs["k"])
	}
	// EDIT-11: the open value is read again.
	if !hasLine(m, "hello world") || hasEditor(m) {
		t.Errorf("the pane does not show the new value:\n%s", screen(m))
	}
}

func TestVIEW11_AC11_TheSavedBytesAreTheTypedBytes(t *testing.T) {
	d := stringDB("x")
	m, f, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e")
	n := len(f.Records())
	typed := "x \r\n\ttab é日本  \n\n  end  "
	m = paste(t, m, typed[1:])
	m = ctrlS(t, m)
	press(t, m, "y")
	if d.Values["k"] != typed {
		t.Errorf("saved %q, typed %q", d.Values["k"], typed)
	}
	if got := writesOf(f, n); len(got) != 1 {
		t.Errorf("sent %v", got)
	}
}

func TestVIEW11_AC11_TypedEnterAndTabAreSingleBytes(t *testing.T) {
	d := stringDB("")
	m, _, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e", "a", "enter", "tab", "b", " ")
	m = ctrlS(t, m)
	press(t, m, "y")
	if d.Values["k"] != "a\n\tb " {
		t.Errorf("saved %q", d.Values["k"])
	}
}

func TestVIEW11_AC11_AnUnchangedValueIsNeverWritten(t *testing.T) {
	d := stringDB("same  \r\n")
	m, f, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e")
	n := len(f.Records())
	m = ctrlS(t, m)
	if got := writesOf(f, n); len(got) != 0 {
		t.Errorf("an unchanged value sent %v", got)
	}
	if hasDialog(m) || hasEditor(m) {
		t.Errorf("a dialog or the editor stays:\n%s", screen(m))
	}
	if !strings.Contains(screen(m), "unchanged") {
		t.Errorf("no flash:\n%s", screen(m))
	}
	// Typing something and typing it back is unchanged too.
	m = press(t, m, "e", "x", "backspace")
	m = ctrlS(t, m)
	if got := writesOf(f, n); len(got) != 0 || hasDialog(m) {
		t.Errorf("x then backspace sent %v", got)
	}
}

func TestEDIT9_EscCancelsTheEditorAndSendsNothing(t *testing.T) {
	d := stringDB("hello")
	m, f, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e", "x", "esc")
	if hasEditor(m) || hasDialog(m) {
		t.Errorf("Esc left an overlay:\n%s", screen(m))
	}
	if got := writesOf(f, 0); len(got) != 0 || d.Values["k"] != "hello" {
		t.Errorf("sent %v, value %q", got, d.Values["k"])
	}
	if !strings.Contains(screen(m), "hello") {
		t.Errorf("the value pane is not back:\n%s", screen(m))
	}
}

func TestEDIT9_NCancelsTheDialogAndGivesTheTextBack(t *testing.T) {
	d := stringDB("hello")
	m, f, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e", "!")
	m = ctrlS(t, m)
	m = press(t, m, "n")
	if got := writesOf(f, 0); len(got) != 0 {
		t.Fatalf("n sent %v", got)
	}
	if lines := boxLines(m, "Edit k (string)"); len(lines) == 0 || lines[0] != "hello!" {
		t.Errorf("the editor does not hold what was typed: %q\n%s", lines, screen(m))
	}
	m = press(t, m, "esc")
	if hasEditor(m) || hasDialog(m) {
		t.Errorf("overlay left:\n%s", screen(m))
	}
}

func TestEDIT4_ABinaryStringCannotBeEdited(t *testing.T) {
	d := stringDB("ab\xff\xfecd")
	m, f, _ := openEdit(t, d, 200, 30)
	n := len(f.Records())
	m = press(t, m, "e")
	if hasEditor(m) || !strings.Contains(screen(m), "binary value: editing is not supported in v1") {
		t.Errorf("screen:\n%s", screen(m))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT4_APagedStringCannotBeEdited(t *testing.T) {
	d := stringDB(strings.Repeat("a", 70000))
	m, f, _ := openEdit(t, d, 200, 30)
	n := len(f.Records())
	m = press(t, m, "e")
	if hasEditor(m) || !strings.Contains(screen(m), "value too large to edit (70000 bytes)") {
		t.Errorf("screen:\n%s", screen(m))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT4_ALongValueIsAbbreviatedInTheDialogButSentWhole(t *testing.T) {
	long := strings.Repeat("0123456789", 100) // 1000 bytes
	d := stringDB(long[:10])
	m, f, _ := openEdit(t, d, 120, 40)
	m = press(t, m, "e")
	n := len(f.Records())
	m = paste(t, m, long[10:])
	m = ctrlS(t, m)
	text := strings.Join(dialogLines(m), "")
	if !strings.Contains(text, "…(1000 bytes)") || strings.Contains(text, long[:300]) || !strings.Contains(text, long[:150]) {
		t.Errorf("dialog = %q", dialogLines(m))
	}
	press(t, m, "y")
	if d.Values["k"] != long {
		t.Errorf("the value sent is %d bytes, want the full 1000", len(d.Values["k"]))
	}
	if got := writesOf(f, n); len(got) != 1 {
		t.Errorf("sent %d writes", len(got))
	}
}

func TestEDIT10_InvalidJSONWarnsAndNeverBlocks(t *testing.T) {
	d := stringDB(`{"a":1}`)
	m, f, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e")
	if strings.Contains(screen(m), "not valid JSON") {
		t.Fatalf("a valid JSON value is warned about:\n%s", screen(m))
	}
	m = press(t, m, "enter", "{")
	if !strings.Contains(screen(m), "not valid JSON (line 2), you can still save") {
		t.Fatalf("no warning:\n%s", screen(m))
	}
	n := len(f.Records())
	m = ctrlS(t, m)
	if !hasDialog(m) {
		t.Fatalf("an invalid JSON value cannot be saved:\n%s", screen(m))
	}
	press(t, m, "y")
	if d.Values["k"] != "{\"a\":1}\n{" || len(writesOf(f, n)) != 1 {
		t.Errorf("saved %q", d.Values["k"])
	}
}

func TestEDIT10_APlainTextValueIsNeverWarnedAbout(t *testing.T) {
	m, _ := openEditor(t, stringDB("hello"), 80, 24)
	m = press(t, m, "!")
	if strings.Contains(screen(m), "not valid JSON") {
		t.Errorf("plain text warned about:\n%s", screen(m))
	}
}

func TestEDIT10_TheWarningGoesWhenTheJSONIsFixed(t *testing.T) {
	m, _ := openEditor(t, stringDB(`{"a":1}`), 80, 24)
	m = press(t, m, "}")
	if !strings.Contains(screen(m), "not valid JSON (line 1)") {
		t.Fatalf("no warning:\n%s", screen(m))
	}
	m = press(t, m, "backspace")
	if strings.Contains(screen(m), "not valid JSON") {
		t.Errorf("the warning stays:\n%s", screen(m))
	}
}

func TestEDIT4_EditKeysApplyOnlyToTheTypesThatHaveThem(t *testing.T) {
	m, _, _ := openEdit(t, stringDB("hello"), 80, 24)
	hint, _ := bars(m)
	if !strings.Contains(hint, "e edit") || strings.Contains(hint, "a add") {
		t.Errorf("string hint bar = %q", hint)
	}
	for _, k := range []string{"a", "d"} {
		m2 := press(t, m, k)
		if hasDialog(m2) || hasEditor(m2) || strings.Contains(screen(m2), "field name") {
			t.Errorf("%s did something on a string:\n%s", k, screen(m2))
		}
	}
	h, _, _ := openEdit(t, hashDB(profile()...), 120, 30)
	hint, _ = bars(h)
	for _, want := range []string{"e edit", "a add", "d delete"} {
		if !strings.Contains(hint, want) {
			t.Errorf("hash hint bar = %q, want %q", hint, want)
		}
	}
}

func TestEDIT3_EOnAHashFieldEditsItsValueAndSendsHSET(t *testing.T) {
	d := hashDB(profile()...)
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j", "e") // email
	if lines := boxLines(m, "Edit user:1042 › email"); len(lines) == 0 || lines[0] != "ada@example.com" {
		t.Fatalf("editor = %q\n%s", lines, screen(m))
	}
	n := len(f.Records())
	m = press(t, m, "backspace", "backspace", "backspace", "o", "r", "g")
	m = ctrlS(t, m)
	if lines := dialogLines(m); !slices.Contains(lines, "HSET user:1042 email ada@example.org ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	m = press(t, m, "y")
	if got := writesOf(f, n); !slices.Equal(got, []string{"HSET user:1042 email ada@example.org"}) {
		t.Errorf("sent %v", got)
	}
	if d.Hashes["user:1042"][1].Value != "ada@example.org" {
		t.Errorf("hash = %v", d.Hashes["user:1042"])
	}
	// EDIT-11: the window is read again and the selection stays on the row.
	if !hasCells(m, "email", "ada@example.org") {
		t.Errorf("the row shows the old value:\n%s", screen(m))
	}
	if !reverseOn.MatchString(rawRow(m, "ada@example.org")) {
		t.Errorf("the selection left the edited row")
	}
	if !strings.Contains(screen(m), "HLEN 4") {
		t.Errorf("title:\n%s", screen(m))
	}
}

func TestEDIT3_AHashValueIsSentByteForByte(t *testing.T) {
	d := hashDB(profile()...)
	m, _, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "e")
	m = paste(t, m, "  \r\n\t日本 ")
	m = ctrlS(t, m)
	press(t, m, "y")
	if got := d.Hashes["user:1042"][0].Value; got != "Ada  \r\n\t日本 " {
		t.Errorf("saved %q", got)
	}
}

func TestEDIT3_AnUnchangedHashValueIsNotWritten(t *testing.T) {
	m, f := openEditor(t, hashDB(profile()...), 90, 30)
	n := len(f.Records())
	m = ctrlS(t, m)
	if got := writesOf(f, n); len(got) != 0 || hasDialog(m) || !strings.Contains(screen(m), "unchanged") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestEDIT3_AAddsAFieldThroughTheFieldPromptThenTheEditor(t *testing.T) {
	d := hashDB(profile()...)
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "a")
	if _, cmd := bars(m); !strings.Contains(screen(m), "field name: █") {
		t.Fatalf("no prompt (%q):\n%s", cmd, screen(m))
	}
	n := len(f.Records())
	m = press(t, m, "c", "i", "t", "y", "enter")
	if lines := boxLines(m, "Edit user:1042 › city"); len(lines) == 0 || lines[0] != "" {
		t.Fatalf("editor = %q\n%s", lines, screen(m))
	}
	m = press(t, m, "P", "a", "r", "i", "s")
	m = ctrlS(t, m)
	lines := dialogLines(m)
	if !slices.Contains(lines, "HSET user:1042 city Paris ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	if strings.Contains(strings.Join(lines, "\n"), "overwritten") {
		t.Errorf("a new field warns about an overwrite: %q", lines)
	}
	m = press(t, m, "y")
	if got := writesOf(f, n); !slices.Equal(got, []string{"HSET user:1042 city Paris"}) {
		t.Errorf("sent %v", got)
	}
	if !hasCells(m, "city", "Paris") || !strings.Contains(screen(m), "HLEN 5") {
		t.Errorf("the new field is not shown:\n%s", screen(m))
	}
}

func TestEDIT3_AddingAnEmptyValueIsAllowed(t *testing.T) {
	d := hashDB(profile()...)
	m, _, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "a", "x", "enter")
	m = ctrlS(t, m)
	if lines := dialogLines(m); !slices.Contains(lines, `HSET user:1042 x "" ?  [y/N]`) {
		t.Fatalf("dialog = %q", lines)
	}
}

func TestEDIT3_AAddingAnExistingFieldSaysItWillBeOverwritten(t *testing.T) {
	m, _, _ := openEdit(t, hashDB(profile()...), 90, 30)
	m = press(t, m, "a", "p", "l", "a", "n", "enter", "x")
	m = ctrlS(t, m)
	lines := dialogLines(m)
	if !slices.Contains(lines, "plan exists and will be overwritten (data loss)") || !slices.Contains(lines, "HSET user:1042 plan x ?  [y/N]") {
		t.Errorf("dialog = %q", lines)
	}
}

func TestEDIT3_AAnEmptyFieldNameIsAnErrorAndNoEditorOpens(t *testing.T) {
	m, f, _ := openEdit(t, hashDB(profile()...), 200, 30)
	n := len(f.Records())
	m = press(t, m, "a", "enter")
	if hasEditor(m) || !strings.Contains(screen(m), "field name is empty") {
		t.Errorf("screen:\n%s", screen(m))
	}
	m = press(t, m, "a", "esc")
	if hasEditor(m) || len(cmdsAfter(f, n)) != 0 {
		t.Errorf("Esc in the prompt did something:\n%s", screen(m))
	}
}

func TestEDIT5_DDeletesTheSelectedFieldWithHDEL(t *testing.T) {
	d := hashDB(profile()...)
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j", "j") // plan
	n := len(f.Records())
	m = press(t, m, "d")
	if lines := dialogLines(m); !slices.Contains(lines, "HDEL user:1042 plan ?  [y/N]") {
		t.Fatalf("dialog = %q\n%s", lines, screen(m))
	}
	if got := writesOf(f, n); len(got) != 0 {
		t.Fatalf("the dialog sent %v", got)
	}
	m = press(t, m, "y")
	if got := writesOf(f, n); !slices.Equal(got, []string{"HDEL user:1042 plan"}) {
		t.Errorf("sent %v", got)
	}
	if hasCells(m, "plan", "pro") || !hasCells(m, "visits", "42") || !strings.Contains(screen(m), "HLEN 3") {
		t.Errorf("the field is still shown:\n%s", screen(m))
	}
	if !reverseOn.MatchString(rawRow(m, "visits")) {
		t.Errorf("the selection should be on the row that took its place")
	}
}

func TestEDIT5_NSendsNothing(t *testing.T) {
	d := hashDB(profile()...)
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "d", "n")
	if got := writesOf(f, 0); len(got) != 0 || len(d.Hashes["user:1042"]) != 4 || hasDialog(m) {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT5_DeletingTheLastFieldClosesThePaneAsTheKeyIsGone(t *testing.T) {
	d := hashDB(testkit.Field{Name: "only", Value: "1"})
	m, _, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "d", "y")
	if !strings.Contains(screen(m), "no longer exists") || hasCells(m, "only", "1") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

func TestEDIT3_AnIncompleteValueIsRefusedAndNothingIsSent(t *testing.T) {
	big := strings.Repeat("v", 5000) // the window keeps 4 KB of a value
	d := hashDB(testkit.Field{Name: "blob", Value: big})
	m, f, _ := openEdit(t, d, 200, 30)
	n := len(f.Records())
	m = press(t, m, "e")
	if hasEditor(m) || !strings.Contains(screen(m), "value too large to edit") {
		t.Errorf("screen:\n%s", screen(m))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT3_ABinaryHashValueCannotBeEdited(t *testing.T) {
	m, _ := openEditor(t, hashDB(testkit.Field{Name: "raw", Value: "\xff\xfe"}), 200, 30)
	if hasEditor(m) || !strings.Contains(screen(m), "binary value: editing is not supported in v1") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

func TestEDIT1_AnEditorWriteIsSentOnceWhateverTheNumberOfYs(t *testing.T) {
	// The write lock and the db tag are ticket 15's: the edit reuses them. y
	// twice must send once.
	d := stringDB("hello")
	m, f, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e", "!")
	m = ctrlS(t, m)
	n := len(f.Records())
	press(t, m, "y", "y")
	if got := writesOf(f, n); len(got) != 1 {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT3_ReadOnlyKeysAreNotInTheTable(t *testing.T) {
	// READ-1 is checked in the keymap's tests; here the editor keys are Write.
	m, _, _ := openEdit(t, hashDB(profile()...), 90, 30)
	help := press(t, m, "?")
	for _, want := range []string{"edit value", "add field", "delete field"} {
		if !strings.Contains(screen(help), want) {
			t.Errorf("help lacks %q:\n%s", want, screen(help))
		}
	}
}

func TestAC7_PasteOutsideTheEditorIsIgnored(t *testing.T) {
	m, _ := startKeys(t, writeDB())
	m = paste(t, m, "hello")
	if hasEditor(m) || hasDialog(m) {
		t.Errorf("a paste opened something:\n%s", screen(m))
	}
}

// Golden screens of ticket 16 (mockup c): the editor over a string, the same
// with the JSON warning, and the HDEL confirm dialog.
func TestGolden_Editor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			w, h := size[0], size[1]
			m, _, _ := openEdit(t, stringDB("Dear Ada,\n\tthanks for the update.  \nBest"), w, h)
			testkit.Golden(t, fmt.Sprintf("testdata/editor_string_%dx%d.golden", w, h), screen(press(t, m, "e"))+"\n")

			m, _, _ = openEdit(t, stringDB(sessionJSON), w, h)
			m = press(t, m, "e", "enter", "{", "enter")
			testkit.Golden(t, fmt.Sprintf("testdata/editor_json_%dx%d.golden", w, h), screen(m)+"\n")

			m, _, _ = openEdit(t, hashDB(profile()...), w, h)
			m = press(t, m, "j", "d")
			testkit.Golden(t, fmt.Sprintf("testdata/hdel_confirm_%dx%d.golden", w, h), screen(m)+"\n")
		})
	}
}

// Review round of ticket 16.

func TestEDIT4_OnlyTheValueArgumentIsAbbreviatedNeverAKeyOrAField(t *testing.T) {
	field := strings.Repeat("f", 300)
	d := hashDB(profile()...)
	m, _, _ := openEdit(t, d, 200, 40)
	m = press(t, m, "a")
	m = press(t, m, strings.Split(field, "")...)
	m = press(t, m, "enter")
	m = paste(t, m, strings.Repeat("v", 400))
	m = ctrlS(t, m)
	text := strings.Join(dialogLines(m), "")
	if !strings.Contains(text, "HSET user:1042 "+field+" ") {
		t.Errorf("the field is not shown whole: %q", dialogLines(m))
	}
	if !strings.Contains(text, strings.Repeat("v", 200)+"…(400 bytes)") || strings.Contains(text, strings.Repeat("v", 201)) {
		t.Errorf("the value is not cut to 200 + the size: %q", dialogLines(m))
	}
	press(t, m, "y")
	if got := d.Hashes["user:1042"][4]; got.Name != field || got.Value != strings.Repeat("v", 400) {
		t.Errorf("sent field %d bytes, value %d bytes", len(got.Name), len(got.Value))
	}
}

func TestEDIT1_AnEditorDialogIgnoresYForTheGracePeriod(t *testing.T) {
	d := stringDB("hello")
	m, f, c := startKeysClock(t, d)
	m = press(t, m, "enter", "e", "!")
	n := len(f.Records())
	m = ctrlS(t, m)
	m = press(t, m, "y") // the key was probably meant for the text
	if got := writesOf(f, n); len(got) != 0 || !hasDialog(m) {
		t.Fatalf("y right after ctrl-s sent %v (dialog %v)", got, hasDialog(m))
	}
	c.now = c.now.Add(400 * time.Millisecond)
	press(t, m, "y")
	if got := writesOf(f, n); len(got) != 1 {
		t.Errorf("y after the grace period sent %v", got)
	}
}

func TestEDIT10_TheWarningFollowsTheElementNotThePaneFormat(t *testing.T) {
	// A plain value edited while the pane shows JSON: no warning.
	m, _, _ := openEdit(t, hashDB(profile()...), 90, 30)
	m = press(t, m, "f", "e", "x") // fmt json; Ada
	if strings.Contains(screen(m), "you can still save") {
		t.Errorf("plain text warned about because the pane is in JSON:\n%s", screen(m))
	}
	// A JSON value in a hash field warns once broken, a plain one in the same hash does not.
	d := hashDB(testkit.Field{Name: "cfg", Value: `{"a":1}`}, testkit.Field{Name: "note", Value: "hi"})
	m, _, _ = openEdit(t, d, 90, 30)
	m = press(t, m, "e", "}")
	if !strings.Contains(screen(m), "not valid JSON (line 1)") {
		t.Errorf("no warning for a broken JSON field:\n%s", screen(m))
	}
	// A JSON scalar is not what the pane tells as JSON (value.Detect): no warning.
	m, _, _ = openEdit(t, stringDB("42"), 80, 24)
	m = press(t, m, "x")
	if strings.Contains(screen(m), "you can still save") {
		t.Errorf("a scalar was treated as JSON:\n%s", screen(m))
	}
}

func TestVIEW11_APastedLoneCRBecomesLFAndCRLFStays(t *testing.T) {
	d := stringDB("")
	m, _, _ := openEdit(t, d, 80, 24)
	m = press(t, m, "e")
	m = paste(t, m, "a\rb\r\nc\r\rd\r")
	m = ctrlS(t, m)
	press(t, m, "y")
	if d.Values["k"] != "a\nb\r\nc\n\nd\n" {
		t.Errorf("saved %q", d.Values["k"])
	}
}

func TestEDIT9_TheDialogFromTheEditorOffersTheWayBack(t *testing.T) {
	m, _, _ := openEdit(t, stringDB("hello"), 80, 24)
	m = press(t, m, "e", "!")
	m = ctrlS(t, m)
	if lines := dialogLines(m); !slices.Contains(lines, "y confirm   n / Esc back to editor") {
		t.Errorf("footer = %q", lines)
	}
	// The key actions' dialogs keep "cancel".
	k, _ := startKeys(t, writeDB())
	if lines := dialogLines(press(t, k, "d")); !slices.Contains(lines, "y confirm   n / Esc cancel") {
		t.Errorf("footer = %q", lines)
	}
}

func TestEDIT11_AfterAWriteOnALaterPageTheViewSaysItIsBackOnTheFirstPage(t *testing.T) {
	d := bigHash(2500)
	m, _, _ := openEdit(t, d, 200, 30)
	m = press(t, m, "m", "e", "!") // page 2, f01000
	m = ctrlS(t, m)
	m = press(t, m, "y")
	if got := d.Hashes["user:1042"][1000].Value; got != "v01000!" {
		t.Fatalf("saved %q", got)
	}
	if !strings.Contains(screen(m), "back at the first page") || !strings.Contains(screen(m), "rows 1–1000") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

func TestEDIT11_AfterAWriteTheEditedFieldIsFoundAgain(t *testing.T) {
	m, _, _ := openEdit(t, hashDB(profile()...), 90, 30)
	m = press(t, m, "a", "a", "a", "enter", "x") // a new field, first in HSCAN order here? it is last
	m = ctrlS(t, m)
	m = press(t, m, "y")
	if !reverseOn.MatchString(rawRow(m, "aa")) {
		t.Errorf("the selection is not on the added field:\n%s", screen(m))
	}
	if strings.Contains(screen(m), "first page") {
		t.Errorf("a one-page hash says it is back on the first page")
	}
}

func TestEDIT11_AnEditOnPageOneKeepsTheSelectionAndSaysNothing(t *testing.T) {
	m, _, _ := openEdit(t, bigHash(2500), 200, 30)
	m = press(t, m, "j", "j", "e", "!")
	m = ctrlS(t, m)
	m = press(t, m, "y")
	if !reverseOn.MatchString(rawRow(m, "f00002")) || strings.Contains(screen(m), "first page") {
		t.Errorf("screen:\n%s", screen(m))
	}
}
