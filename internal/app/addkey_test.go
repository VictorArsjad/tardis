package app_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// Ticket 17, EDIT-5: `a` in the keys list creates a key: name, data type, then
// the value or the type's first element, then the confirm dialog.

// startAdd is the keys list on a w x h terminal with the stepping clock.
func startAdd(t *testing.T, d *db, w, h int) (tea.Model, *executor.Fake) {
	t.Helper()
	f := executor.NewFake(t)
	testkit.GuardValueReads(t, f)
	installDB(f, d)
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: &stepClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}})
	m, _ = run(t, m, m.Init()())
	return resizeTo(t, m, w, h), f
}

func typed(t *testing.T, m tea.Model, text string) tea.Model {
	t.Helper()
	return press(t, m, strings.Split(text, "")...)
}

func existing() *db {
	return &db{Names: []string{"queue", "tags"}, Sets: map[string][]string{"tags": {"a"}}}
}

// chooseType walks the chooser to the nth type (0 string, 1 hash, 2 list, 3 set, 4 zset).
func chooseType(t *testing.T, m tea.Model, n int) tea.Model {
	t.Helper()
	for range n {
		m = press(t, m, "j")
	}
	return press(t, m, "enter")
}

func TestEDIT5_AAsksForTheKeyNameThenTheTypeInAChooser(t *testing.T) {
	m, f := startAdd(t, existing(), 120, 30)
	n := len(f.Records())
	m = press(t, m, "a")
	if !strings.Contains(screen(m), "new key name: █") {
		t.Fatalf("no name prompt:\n%s", screen(m))
	}
	m = typed(t, m, "fresh")
	m = press(t, m, "enter")
	lines := boxLines(m, "New key fresh")
	for _, want := range []string{"> string", "  hash", "  list", "  set", "  sorted set"} {
		if !slices.Contains(lines, want) {
			t.Errorf("the chooser lacks %q: %q", want, lines)
		}
	}
	for _, l := range lines {
		if strings.Contains(l, "stream") {
			t.Errorf("a stream cannot be created in v1: %q", lines)
		}
	}
	if !slices.Contains(lines, "j/k move   Enter choose   Esc cancel") {
		t.Errorf("no footer: %q", lines)
	}
	m = press(t, m, "j", "j")
	if lines := boxLines(m, "New key fresh"); !slices.Contains(lines, "> list") {
		t.Errorf("j j should select list: %q", lines)
	}
	m = press(t, m, "k", "k", "k") // stays on the first
	if lines := boxLines(m, "New key fresh"); !slices.Contains(lines, "> string") {
		t.Errorf("k does not stop at the top: %q", lines)
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("the wizard sent %v before any dialog", got)
	}
}

func TestEDIT5_AStringIsCreatedWithSETNX(t *testing.T) {
	d := existing()
	m, f := startAdd(t, d, 120, 30)
	m = typed(t, press(t, m, "a"), "fresh")
	m = chooseType(t, press(t, m, "enter"), 0)
	if !hasBox(m, "New key fresh") || hasEditor(m) {
		t.Fatalf("no editor:\n%s", screen(m))
	}
	m = ctrlS(t, typed(t, m, "hello"))
	if lines := dialogLines(m); !slices.Equal(lines, []string{"SET fresh hello NX ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	got := cmdsAfter(f, n)
	if !slices.Contains(got, "SET fresh hello NX") || d.Values["fresh"] != "hello" {
		t.Errorf("sent %v", got)
	}
	if !strings.Contains(screen(m), "created fresh") {
		t.Errorf("no flash:\n%s", screen(m))
	}
	if !slices.ContainsFunc(got, func(c string) bool { return strings.HasPrefix(c, "SCAN 0") }) {
		t.Errorf("the keys list is not scanned again: %v", got)
	}
	if !strings.Contains(screen(m), "fresh") {
		t.Errorf("the new key is not listed:\n%s", screen(m))
	}
}

func TestEDIT5_AnExistingStringKeyIsNotOverwritten(t *testing.T) {
	d := &db{Names: []string{"queue"}, Values: map[string]string{"queue": "keep"}}
	m, _ := startAdd(t, d, 200, 30)
	m = typed(t, press(t, m, "a"), "queue")
	m = chooseType(t, press(t, m, "enter"), 0)
	m = ctrlS(t, typed(t, m, "x"))
	m = press(t, m, "y")
	if d.Values["queue"] != "keep" || !strings.Contains(screen(m), "key already exists, nothing written") {
		t.Errorf("value %q:\n%s", d.Values["queue"], screen(m))
	}
	if strings.Contains(screen(m), "created") {
		t.Errorf("says created:\n%s", screen(m))
	}
}

func TestEDIT5_AHashIsCreatedWithAFieldNameThenAValue(t *testing.T) {
	d := existing()
	m, f := startAdd(t, d, 120, 30)
	m = typed(t, press(t, m, "a"), "h1")
	m = chooseType(t, press(t, m, "enter"), 1)
	if !strings.Contains(screen(m), "field name: █") {
		t.Fatalf("no field prompt:\n%s", screen(m))
	}
	m = typed(t, m, "f")
	m = press(t, m, "enter")
	m = ctrlS(t, typed(t, m, "v"))
	if lines := dialogLines(m); !slices.Equal(lines, []string{"HSET h1 f v ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"HSET h1 f v"}) || d.TypeOf("h1") != "hash" {
		t.Errorf("sent %v", got)
	}
	if !strings.Contains(screen(m), "created h1") {
		t.Errorf("no flash:\n%s", screen(m))
	}
}

func TestEDIT5_AListIsCreatedWithRPUSH(t *testing.T) {
	d := existing()
	m, f := startAdd(t, d, 120, 30)
	m = typed(t, press(t, m, "a"), "l1")
	m = chooseType(t, press(t, m, "enter"), 2)
	m = ctrlS(t, typed(t, m, "first"))
	if lines := dialogLines(m); !slices.Equal(lines, []string{"RPUSH l1 first ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"RPUSH l1 first"}) || !slices.Equal(d.Lists["l1"], []string{"first"}) {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT5_ASetIsCreatedWithSADD(t *testing.T) {
	d := existing()
	m, f := startAdd(t, d, 120, 30)
	m = typed(t, press(t, m, "a"), "s1")
	m = chooseType(t, press(t, m, "enter"), 3)
	m = ctrlS(t, typed(t, m, "m"))
	if lines := dialogLines(m); !slices.Equal(lines, []string{"SADD s1 m ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"SADD s1 m"}) || !slices.Equal(d.Sets["s1"], []string{"m"}) {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT5_ASortedSetIsCreatedWithAScoreThenAMember(t *testing.T) {
	d := existing()
	m, f := startAdd(t, d, 120, 30)
	m = typed(t, press(t, m, "a"), "z1")
	m = chooseType(t, press(t, m, "enter"), 4)
	if !strings.Contains(screen(m), "score: █") {
		t.Fatalf("no score prompt:\n%s", screen(m))
	}
	m = typed(t, m, "2.5")
	m = press(t, m, "enter")
	m = ctrlS(t, typed(t, m, "m"))
	if lines := dialogLines(m); !slices.Equal(lines, []string{"ZADD z1 2.5 m ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"ZADD z1 2.5 m"}) || d.TypeOf("z1") != "zset" {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT5_ABadScoreStopsTheSortedSetWizard(t *testing.T) {
	m, _ := startAdd(t, existing(), 200, 30)
	m = typed(t, press(t, m, "a"), "z1")
	m = chooseType(t, press(t, m, "enter"), 4)
	m = typed(t, m, "nan")
	m = press(t, m, "enter")
	if hasBox(m, "New key") || !strings.Contains(screen(m), "score must be a number") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

// For a type with no NX of its own, EXISTS is checked when y is pressed: a
// key that is there is never added to by a "create".
func TestEDIT5_AnExistingKeyOfAnotherTypeIsNotAddedTo(t *testing.T) {
	d := existing()
	m, f := startAdd(t, d, 200, 30)
	m = typed(t, press(t, m, "a"), "tags")
	m = chooseType(t, press(t, m, "enter"), 3) // set: SADD would just add a member
	m = ctrlS(t, typed(t, m, "new"))
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); len(got) != 0 || !slices.Equal(d.Sets["tags"], []string{"a"}) {
		t.Errorf("sent %v, set %v", got, d.Sets["tags"])
	}
	if !strings.Contains(screen(m), "key already exists, nothing written") {
		t.Errorf("no message:\n%s", screen(m))
	}
}

func TestEDIT5_AnEmptyKeyNameIsAnError(t *testing.T) {
	m, f := startAdd(t, existing(), 200, 30)
	n := len(f.Records())
	m = press(t, m, "a", "enter")
	if hasBox(m, "New key") || !strings.Contains(screen(m), "key name is empty") {
		t.Errorf("screen:\n%s", screen(m))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

// Esc at every step of the wizard sends nothing and leaves nothing open.
func TestEDIT5_EscAtEveryStepOfTheWizardSendsNothing(t *testing.T) {
	steps := map[string]func(*testing.T, tea.Model) tea.Model{
		"name prompt": func(t *testing.T, m tea.Model) tea.Model { return press(t, typed(t, press(t, m, "a"), "k"), "esc") },
		"chooser": func(t *testing.T, m tea.Model) tea.Model {
			return press(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), "esc")
		},
		"string editor": func(t *testing.T, m tea.Model) tea.Model {
			return press(t, chooseType(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), 0), "esc")
		},
		"hash field prompt": func(t *testing.T, m tea.Model) tea.Model {
			return press(t, chooseType(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), 1), "esc")
		},
		"hash editor": func(t *testing.T, m tea.Model) tea.Model {
			m = chooseType(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), 1)
			return press(t, press(t, typed(t, m, "f"), "enter"), "esc")
		},
		"list editor": func(t *testing.T, m tea.Model) tea.Model {
			return press(t, chooseType(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), 2), "esc")
		},
		"set editor": func(t *testing.T, m tea.Model) tea.Model {
			return press(t, chooseType(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), 3), "esc")
		},
		"zset score prompt": func(t *testing.T, m tea.Model) tea.Model {
			return press(t, chooseType(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), 4), "esc")
		},
		"zset editor": func(t *testing.T, m tea.Model) tea.Model {
			m = chooseType(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), 4)
			return press(t, press(t, typed(t, m, "1"), "enter"), "esc")
		},
		"dialog (n, then Esc in the editor)": func(t *testing.T, m tea.Model) tea.Model {
			m = ctrlS(t, typed(t, chooseType(t, press(t, typed(t, press(t, m, "a"), "k"), "enter"), 0), "v"))
			return press(t, press(t, m, "n"), "esc")
		},
	}
	for name, step := range steps {
		d := existing()
		m, f := startAdd(t, d, 120, 30)
		n := len(f.Records())
		m = step(t, m)
		if got := cmdsAfter(f, n); len(got) != 0 {
			t.Errorf("%s: sent %v", name, got)
		}
		if hasDialog(m) || hasBox(m, "New key") || strings.Contains(screen(m), "name: █") || strings.Contains(screen(m), "score: █") {
			t.Errorf("%s: something is still open:\n%s", name, screen(m))
		}
		if len(d.Names) != 2 {
			t.Errorf("%s: keys %v", name, d.Names)
		}
	}
}

func TestEDIT5_TheWizardDoesNotChangeTheFilter(t *testing.T) {
	m, _ := startAdd(t, existing(), 120, 30)
	m = press(t, m, "/", "q", "enter")
	m = typed(t, press(t, m, "a"), "zzz")
	m = chooseType(t, press(t, m, "enter"), 2)
	m = ctrlS(t, typed(t, m, "v"))
	m = press(t, m, "y")
	if !strings.Contains(screen(m), "created zzz") {
		t.Errorf("screen:\n%s", screen(m))
	}
	if hint, _ := bars(m); !strings.Contains(hint, "clear filter") {
		t.Errorf("the filter was cleared: %q", hint)
	}
}

func TestEDIT5_TheKeyNameIsSentAsTyped(t *testing.T) {
	d := existing()
	m, f := startAdd(t, d, 120, 30)
	m = typed(t, press(t, m, "a"), "user:é 1")
	m = chooseType(t, press(t, m, "enter"), 0)
	m = ctrlS(t, typed(t, m, "v"))
	n := len(f.Records())
	press(t, m, "y")
	if _, ok := d.Values["user:é 1"]; !ok {
		t.Errorf("keys %v, sent %v", d.Names, cmdsAfter(f, n))
	}
}

func TestEDIT5_AAnywhereButTheKeysListDoesNotOpenTheWizard(t *testing.T) {
	m, _, _ := openEdit(t, stringDB("x"), 120, 30)
	m = press(t, m, "a")
	if strings.Contains(screen(m), "new key name") {
		t.Errorf("the wizard opened over a string:\n%s", screen(m))
	}
}

func TestGolden_AddKeyChooserAndScorePrompt(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		w, h := size[0], size[1]
		m, _ := startAdd(t, existing(), w, h)
		m = typed(t, press(t, m, "a"), "fresh")
		m = press(t, m, "enter", "j")
		testkit.Golden(t, goldenName("addkey_chooser", w, h), screen(m)+"\n")

		m, _, _ = openEdit(t, board(), w, h)
		m = press(t, m, "j", "e")
		testkit.Golden(t, goldenName("zset_score_prompt", w, h), screen(m)+"\n")
	}
}

func TestGolden_ListDeleteAndAtomicSetEditDialogs(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		w, h := size[0], size[1]
		m, _, _ := openEdit(t, listDB("x", "y", "x", "z"), w, h)
		m = press(t, m, "j", "j", "d")
		testkit.Golden(t, goldenName("list_delete_confirm", w, h), maskTombstone(screen(m))+"\n")

		m, _, _ = openEdit(t, setDB("red", "green", "blue"), w, h)
		m = ctrlS(t, press(t, m, "j", "e", "!"))
		testkit.Golden(t, goldenName("set_edit_confirm", w, h), screen(m)+"\n")
	}
}

func goldenName(base string, w, h int) string {
	return fmt.Sprintf("testdata/%s_%dx%d.golden", base, w, h)
}

var tombstoneRE = regexp.MustCompile(tombPrefix + "[0-9a-f]{32}")

// maskTombstone makes the random tombstone a fixed text of the same width.
func maskTombstone(s string) string {
	return tombstoneRE.ReplaceAllString(s, tombPrefix+strings.Repeat("0", 32))
}
