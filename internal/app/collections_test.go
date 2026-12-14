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

// Ticket 17: edit lists, sets and sorted sets. The model runs on the scripted
// Keyspace, which answers LSET, LREM, SADD, ZADD ... with Redis's semantics.

const tombPrefix = "__tardis_del_"

// elemWrites are the data-changing commands of the collections sent after record n.
func elemWrites(f *executor.Fake, n int) []string {
	var out []string
	for _, c := range cmdsAfter(f, n) {
		if w, _, _ := strings.Cut(c, " "); slices.Contains([]string{"LSET", "LREM", "RPUSH", "SADD", "SREM", "ZADD", "ZREM", "SET", "HSET"}, w) {
			out = append(out, c)
		}
	}
	return out
}

func hasBox(m tea.Model, title string) bool { return boxLines(m, title) != nil }

// tombstoneOf is the tombstone in the delete dialog's LSET line.
func tombstoneOf(t *testing.T, m tea.Model) string {
	t.Helper()
	for _, l := range dialogCmds(m) {
		if f := strings.Fields(l); len(f) == 4 && f[0] == "LSET" {
			return f[3]
		}
	}
	t.Fatalf("no LSET line in the dialog %q", dialogCmds(m))
	return ""
}

func abcd() *db { return listDB("a", "b", "c", "d") }

func TestEDIT3_EOnAListItemEditsItWithLSET(t *testing.T) {
	d := abcd()
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j") // b, index 1
	n := len(f.Records())
	m = press(t, m, "e")
	if got := cmdsAfter(f, n); !slices.Equal(got, []string{"LINDEX jobs 1"}) {
		t.Errorf("e sent %v, want the re-read of the item first", got)
	}
	if lines := boxLines(m, "Edit jobs"); len(lines) == 0 || lines[0] != "b" {
		t.Fatalf("editor = %q\n%s", lines, screen(m))
	}
	m = press(t, m, "!")
	m = ctrlS(t, m)
	if lines := dialogCmds(m); !slices.Contains(lines, "LSET jobs 1 b! ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	n = len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"LSET jobs 1 b!"}) {
		t.Errorf("sent %v", got)
	}
	if !slices.Equal(d.Lists["jobs"], []string{"a", "b!", "c", "d"}) || !hasCells(m, "1", "b!") {
		t.Errorf("list %v:\n%s", d.Lists["jobs"], screen(m))
	}
}

func TestEDIT3_AnUnchangedListItemIsNotWritten(t *testing.T) {
	m, f, _ := openEdit(t, abcd(), 90, 30)
	n := len(f.Records())
	m = ctrlS(t, press(t, m, "e"))
	if got := elemWrites(f, n); len(got) != 0 || hasDialog(m) || !strings.Contains(screen(m), "unchanged") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestEDIT3_AAddsAListItemWithRPUSHAndSelectsIt(t *testing.T) {
	d := abcd()
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "a")
	if !hasBox(m, "Add to jobs") {
		t.Fatalf("no editor:\n%s", screen(m))
	}
	m = press(t, m, "n", "e", "w")
	m = ctrlS(t, m)
	if lines := dialogCmds(m); !slices.Contains(lines, "RPUSH jobs new ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"RPUSH jobs new"}) {
		t.Errorf("sent %v", got)
	}
	if !slices.Equal(d.Lists["jobs"], []string{"a", "b", "c", "d", "new"}) || !reverseOn.MatchString(rawRow(m, "new")) {
		t.Errorf("list %v, the new item is not selected:\n%s", d.Lists["jobs"], screen(m))
	}
}

// The ticket's requirement: the item at the selected index goes, not the first
// item with the same value.
func TestEDIT3_AC7_DeletingAListItemRemovesTheSelectedIndexNotAnEarlierDuplicate(t *testing.T) {
	d := listDB("x", "y", "x", "z")
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j", "j") // the second x, index 2
	n := len(f.Records())
	m = press(t, m, "d")
	tomb := tombstoneOf(t, m)
	if !strings.HasPrefix(tomb, tombPrefix) || len(tomb) != len(tombPrefix)+32 {
		t.Errorf("tombstone %q is not the prefix and 16 random bytes in hex", tomb)
	}
	want := []string{"LSET jobs 2 " + tomb, "LREM jobs 1 " + tomb + " ?  [y/N]"}
	if lines := dialogCmds(m); !slices.Equal(lines, want) {
		t.Fatalf("dialog = %q, want both commands in one dialog %q", lines, want)
	}
	if got := elemWrites(f, n); len(got) != 0 {
		t.Fatalf("the dialog sent %v", got)
	}
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"LSET jobs 2 " + tomb, "LREM jobs 1 " + tomb}) {
		t.Errorf("sent %v, want LSET then LREM", got)
	}
	if !slices.Equal(d.Lists["jobs"], []string{"x", "y", "z"}) {
		t.Errorf("list = %v: the wrong x went (a bare LREM x would leave [y x z])", d.Lists["jobs"])
	}
	if !strings.Contains(screen(m), "LLEN 3") {
		t.Errorf("the pane is not read again:\n%s", screen(m))
	}
}

func TestEDIT3_EachListDeleteUsesItsOwnTombstone(t *testing.T) {
	m, _, _ := openEdit(t, abcd(), 90, 30)
	a := tombstoneOf(t, press(t, m, "d"))
	b := tombstoneOf(t, press(t, press(t, m, "d", "n"), "d"))
	if a == b {
		t.Errorf("two deletes share the tombstone %q", a)
	}
}

func TestEDIT3_NOnTheListDeleteSendsNothing(t *testing.T) {
	d := abcd()
	m, f, _ := openEdit(t, d, 90, 30)
	n := len(f.Records())
	m = press(t, m, "d", "n")
	if got := elemWrites(f, n); len(got) != 0 || hasDialog(m) || len(d.Lists["jobs"]) != 4 {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT3_AListThatMovedUnderTheWindowRefusesDeleteAndEdit(t *testing.T) {
	for _, key := range []string{"d", "e"} {
		d := abcd()
		m, f, _ := openEdit(t, d, 200, 30)
		m = press(t, m, "j")                                  // b, index 1
		d.Lists["jobs"] = []string{"new", "a", "b", "c", "d"} // pushed at the head: index 1 is a now
		n := len(f.Records())
		m = press(t, m, key)
		if got := cmdsAfter(f, n); !slices.Equal(got, []string{"LINDEX jobs 1"}) {
			t.Errorf("%s sent %v", key, got)
		}
		if hasDialog(m) || hasEditor(m) || !strings.Contains(screen(m), "item changed, reload") {
			t.Errorf("%s: screen:\n%s", key, screen(m))
		}
	}
}

func TestEDIT3_AListThatChangesBetweenTheDialogAndYIsNotWritten(t *testing.T) {
	d := abcd()
	m, f, _ := openEdit(t, d, 200, 30)
	m = press(t, m, "j", "d")
	d.Lists["jobs"] = []string{"new", "a", "b", "c", "d"}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); len(got) != 0 {
		t.Errorf("sent %v after the list moved", got)
	}
	if !strings.Contains(screen(m), "item changed, reload") {
		t.Errorf("no message:\n%s", screen(m))
	}
	if !slices.Equal(d.Lists["jobs"], []string{"new", "a", "b", "c", "d"}) {
		t.Errorf("list = %v", d.Lists["jobs"])
	}
}

func TestEDIT3_AnIncompleteListItemCannotBeEditedOrDeleted(t *testing.T) {
	d := listDB("small", strings.Repeat("v", 5000))
	m, f, _ := openEdit(t, d, 200, 30)
	m = press(t, m, "j")
	n := len(f.Records())
	for _, k := range []string{"e", "d"} {
		m = press(t, m, k)
		if hasDialog(m) || hasEditor(m) || !strings.Contains(screen(m), "too large") {
			t.Errorf("%s: screen:\n%s", k, screen(m))
		}
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT3_ABinaryListItemCannotBeEdited(t *testing.T) {
	m, _, _ := openEdit(t, listDB("\xff\xfe"), 200, 30)
	m = press(t, m, "e")
	if hasEditor(m) || !strings.Contains(screen(m), "binary value") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

func TestEDIT9_EscInTheListEditorSendsNothing(t *testing.T) {
	d := abcd()
	m, f, _ := openEdit(t, d, 90, 30)
	n := len(f.Records())
	m = press(t, m, "e", "x", "esc")
	m = press(t, m, "a", "x", "esc")
	if got := elemWrites(f, n); len(got) != 0 || hasEditor(m) {
		t.Errorf("sent %v", got)
	}
}

// Sets.

func TestEDIT4_AAddsASetMemberWithSADD(t *testing.T) {
	d := setDB("red", "green")
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "a", "b", "l", "u", "e")
	m = ctrlS(t, m)
	if lines := dialogCmds(m); !slices.Contains(lines, "SADD tags blue ?  [y/N]") {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"SADD tags blue"}) || !hasCells(m, "blue") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestEDIT4_AAddingAMemberThatIsThereSaysSo(t *testing.T) {
	m, _, _ := openEdit(t, setDB("red", "green"), 90, 30)
	m = press(t, m, "a", "r", "e", "d")
	m = ctrlS(t, m)
	if text := strings.Join(dialogCmds(m), "\n"); !strings.Contains(text, "already in the set") {
		t.Errorf("dialog = %q", dialogCmds(m))
	}
}

func TestEDIT5_DDeletesTheSelectedSetMemberWithSREM(t *testing.T) {
	d := setDB("red", "green", "blue")
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j", "d")
	if lines := dialogCmds(m); !slices.Equal(lines, []string{"SREM tags green ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"SREM tags green"}) || hasCells(m, "green") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestEDIT4_EOnASetMemberIsOneAtomicDialogOfSREMAndSADD(t *testing.T) {
	d := setDB("red", "green", "blue")
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j", "e")
	if lines := boxLines(m, "Edit tags"); len(lines) == 0 || lines[0] != "green" {
		t.Fatalf("editor = %q", lines)
	}
	m = press(t, m, "!")
	m = ctrlS(t, m)
	want := []string{"SREM tags green", "SADD tags green! ?  [y/N]"}
	if lines := dialogCmds(m); !slices.Equal(lines, want) {
		t.Fatalf("dialog = %q, want %q", lines, want)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := cmdsAfter(f, n); !slices.Equal(got[:4], []string{"MULTI", "SREM tags green", "SADD tags green!", "EXEC"}) {
		t.Errorf("sent %v, want MULTI SREM SADD EXEC", got)
	}
	if slices.Contains(d.Sets["tags"], "green") || !slices.Contains(d.Sets["tags"], "green!") || !hasCells(m, "green!") {
		t.Errorf("set %v:\n%s", d.Sets["tags"], screen(m))
	}
}

func TestEDIT4_AnUnchangedSetMemberSendsNothing(t *testing.T) {
	m, f, _ := openEdit(t, setDB("red"), 90, 30)
	n := len(f.Records())
	m = ctrlS(t, press(t, m, "e"))
	if got := cmdsAfter(f, n); len(got) != 0 || hasDialog(m) {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT4_RenamingToAMemberThatExistsSaysTheOldOneIsJustRemoved(t *testing.T) {
	m, _, _ := openEdit(t, setDB("red", "green"), 90, 30)
	m = press(t, m, "e", "backspace", "backspace", "backspace")
	m = press(t, m, "g", "r", "e", "e", "n")
	m = ctrlS(t, m)
	if text := strings.Join(dialogCmds(m), "\n"); !strings.Contains(text, "already in the set; the old member will just be removed") {
		t.Errorf("dialog = %q", dialogCmds(m))
	}
}

func TestEDIT4_ABinarySetMemberCannotBeEdited(t *testing.T) {
	m, _, _ := openEdit(t, setDB("\xff\xfe"), 90, 30)
	m = press(t, m, "e")
	if hasEditor(m) || !strings.Contains(screen(m), "binary value") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

// Sorted sets.

func board() *db {
	return zsetDB(testkit.ZMember{Member: "ada", Score: "10"}, testkit.ZMember{Member: "bob", Score: "20.5"}, testkit.ZMember{Member: "cy", Score: "30"})
}

func TestEDIT3_EOnAZSetMemberPromptsForTheScoreAndSendsZADDXX(t *testing.T) {
	d := board()
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j", "e")
	if _, cmd := bars(m); !strings.Contains(screen(m), "score for bob: 20.5█") {
		t.Fatalf("no prefilled score prompt (%q):\n%s", cmd, screen(m))
	}
	m = press(t, m, "backspace", "backspace", "backspace", "backspace", "5", "0", "enter")
	if lines := dialogCmds(m); !slices.Equal(lines, []string{"ZADD board XX 50 bob ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"ZADD board XX 50 bob"}) {
		t.Errorf("sent %v", got)
	}
	if !hasCells(m, "bob", "50") || !reverseOn.MatchString(rawRow(m, "bob")) {
		t.Errorf("the member is not shown with its score, selected:\n%s", screen(m))
	}
}

func TestEDIT3_AScoreIsSentAsTypedAndInfIsAccepted(t *testing.T) {
	for _, score := range []string{"inf", "-inf", "+inf", "1e3", "-0.5", "007"} {
		d := board()
		m, f, _ := openEdit(t, d, 90, 30)
		m = press(t, m, "e", "ctrl+u")
		m = press(t, m, strings.Split(score, "")...)
		m = press(t, m, "enter")
		if lines := dialogCmds(m); !slices.Equal(lines, []string{"ZADD board XX " + score + " ada ?  [y/N]"}) {
			t.Errorf("%s: dialog = %q\n%s", score, lines, screen(m))
			continue
		}
		n := len(f.Records())
		press(t, m, "y")
		if got := elemWrites(f, n); !slices.Equal(got, []string{"ZADD board XX " + score + " ada"}) {
			t.Errorf("%s: sent %v", score, got)
		}
	}
}

func TestEDIT3_AJunkScoreIsRefusedBeforeAnyDialog(t *testing.T) {
	for _, score := range []string{"nan", "NaN", "abc", "", "1e999", "1 2", "12abc"} {
		m, f, _ := openEdit(t, board(), 200, 30)
		m = press(t, m, "e", "ctrl+u")
		if score != "" {
			m = press(t, m, strings.Split(score, "")...)
		}
		n := len(f.Records())
		m = press(t, m, "enter")
		if hasDialog(m) || !strings.Contains(screen(m), "score must be a number") {
			t.Errorf("%q: screen:\n%s", score, screen(m))
		}
		if got := cmdsAfter(f, n); len(got) != 0 {
			t.Errorf("%q: sent %v", score, got)
		}
	}
}

func TestEDIT3_AnUnchangedScoreSendsNothing(t *testing.T) {
	m, f, _ := openEdit(t, board(), 90, 30)
	n := len(f.Records())
	m = press(t, m, "e", "enter")
	if got := cmdsAfter(f, n); len(got) != 0 || hasDialog(m) || !strings.Contains(screen(m), "unchanged") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestEDIT3_AAddsAZSetMemberThroughTheScorePromptThenTheEditor(t *testing.T) {
	d := board()
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "a")
	if !strings.Contains(screen(m), "score: █") {
		t.Fatalf("no score prompt:\n%s", screen(m))
	}
	m = press(t, m, "7", "enter")
	if !hasBox(m, "Add to board") {
		t.Fatalf("no editor for the member:\n%s", screen(m))
	}
	m = press(t, m, "d", "a", "n")
	m = ctrlS(t, m)
	if lines := dialogCmds(m); !slices.Equal(lines, []string{"ZADD board 7 dan ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"ZADD board 7 dan"}) || !hasCells(m, "dan", "7") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestEDIT3_AAddingAMemberThatIsThereSaysItsScoreWillChange(t *testing.T) {
	m, _, _ := openEdit(t, board(), 90, 30)
	m = press(t, m, "a", "1", "enter", "a", "d", "a")
	m = ctrlS(t, m)
	if text := strings.Join(dialogCmds(m), "\n"); !strings.Contains(text, "already in the sorted set") {
		t.Errorf("dialog = %q", dialogCmds(m))
	}
}

func TestEDIT3_AAddingAZSetMemberWithABadScoreOpensNoEditor(t *testing.T) {
	m, _, _ := openEdit(t, board(), 200, 30)
	m = press(t, m, "a", "x", "enter")
	if hasBox(m, "Add to board") || !strings.Contains(screen(m), "score must be a number") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

func TestEDIT5_DDeletesTheSelectedZSetMemberWithZREM(t *testing.T) {
	d := board()
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j", "d")
	if lines := dialogCmds(m); !slices.Equal(lines, []string{"ZREM board bob ?  [y/N]"}) {
		t.Fatalf("dialog = %q", lines)
	}
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); !slices.Equal(got, []string{"ZREM board bob"}) || hasCells(m, "bob", "20.5") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

func TestEDIT9_EscAtEveryStepOfAZSetEditSendsNothing(t *testing.T) {
	m, f, _ := openEdit(t, board(), 90, 30)
	n := len(f.Records())
	m = press(t, m, "e", "esc")                    // the score prompt
	m = press(t, m, "a", "esc")                    // the score prompt of an add
	m = press(t, m, "a", "5", "enter", "x", "esc") // the member editor
	m = press(t, m, "d", "n")                      // the dialog
	if got := cmdsAfter(f, n); len(got) != 0 || hasDialog(m) || hasBox(m, "Add to") {
		t.Errorf("sent %v:\n%s", got, screen(m))
	}
}

// What the element keys do per type is shown in the help and the hint bar.

func TestEDIT11_AfterAListEditTheViewIsReadAgainFromTheServer(t *testing.T) {
	d := abcd()
	m, f, _ := openEdit(t, d, 90, 30)
	m = press(t, m, "j", "e", "!")
	m = ctrlS(t, m)
	n := len(f.Records())
	press(t, m, "y")
	got := strings.Join(cmdsAfter(f, n), " | ")
	if !strings.Contains(got, "LSET jobs 1 b!") || !strings.Contains(got, "LLEN jobs | LRANGE jobs 0 999") {
		t.Errorf("sent %s", got)
	}
}

func TestEDIT1_AListDeleteIsSentOnceWhateverTheNumberOfYs(t *testing.T) {
	m, f, _ := openEdit(t, abcd(), 90, 30)
	m = press(t, m, "d")
	n := len(f.Records())
	press(t, m, "y", "y", "y")
	if got := elemWrites(f, n); len(got) != 2 {
		t.Errorf("sent %v", got)
	}
}

func TestEDIT1_AListDeleteDialogOpenedByAReplyIgnoresYForTheGracePeriod(t *testing.T) {
	d := abcd()
	m, f, c := startKeysClock(t, d)
	m = press(t, m, "enter", "d")
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); len(got) != 0 || !hasDialog(m) {
		t.Errorf("y at once sent %v", got)
	}
	c.now = c.now.Add(400 * time.Millisecond)
	press(t, m, "y")
	if got := elemWrites(f, n); len(got) != 2 {
		t.Errorf("y after the grace period sent %v", got)
	}
}

// dialogCmds is dialogLines without the blank rows and the footer: the commands
// and the notes.
func dialogCmds(m tea.Model) []string {
	var out []string
	for _, l := range dialogLines(m) {
		if l != "" && !strings.HasPrefix(l, "y confirm") {
			out = append(out, l)
		}
	}
	return out
}

// The delete is one MULTI/EXEC: no other client sees the tombstone, and a
// failing LSET leaves the LREM nothing to remove.
func TestEDIT3_TheListDeleteIsOneMultiExec(t *testing.T) {
	d := abcd()
	m, f, _ := openEdit(t, d, 120, 30)
	m = press(t, m, "j", "j", "d")
	tomb := tombstoneOf(t, m)
	n := len(f.Records())
	press(t, m, "y")
	got := cmdsAfter(f, n)
	want := []string{"LINDEX jobs 2", "MULTI", "LSET jobs 2 " + tomb, "LREM jobs 1 " + tomb, "EXEC"}
	if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Errorf("sent %v, want %v first (the LINDEX is the check at y)", got, want)
	}
	if !slices.Equal(d.Lists["jobs"], []string{"a", "b", "d"}) {
		t.Errorf("list = %v", d.Lists["jobs"])
	}
}

func TestEDIT3_AFailingLSETInTheTransactionLeavesTheListAlone(t *testing.T) {
	d := abcd()
	m, f, _ := openEdit(t, d, 200, 30)
	m = press(t, m, "d")
	f.Script("LSET", executor.Reply{Err: errors.New("ERR index out of range")}, 0)
	n := len(f.Records())
	m = press(t, m, "y")
	if !slices.Contains(cmdsAfter(f, n), "EXEC") {
		t.Errorf("not a transaction: %v", cmdsAfter(f, n))
	}
	if !strings.Contains(screen(m), "ERR index out of range") || !slices.Equal(d.Lists["jobs"], []string{"a", "b", "c", "d"}) {
		t.Errorf("list %v:\n%s", d.Lists["jobs"], screen(m))
	}
	for _, v := range d.Lists["jobs"] {
		if strings.HasPrefix(v, tombPrefix) {
			t.Errorf("a tombstone is left: %v", d.Lists["jobs"])
		}
	}
}

// A reply that arrives after `:db` belongs to another database: it is dropped,
// and the new database's screen is not touched by it (wrote: w.db != m.db).
func TestEDIT1_AWriteReplyAfterADBSwitchIsDropped(t *testing.T) {
	m, f, _ := openEdit(t, abcd(), 120, 30)
	selectOK(f)
	m = press(t, m, "d")
	m, cmd := pressCmd(m, "y")
	m = press(t, m, ":", "d", "b", " ", "1", "enter")
	before := screen(m)
	m, _ = run(t, m, cmd())
	if strings.Contains(screen(m), "LLEN") != strings.Contains(before, "LLEN") {
		t.Errorf("the reply changed the screen of the other database:\n%s", screen(m))
	}
}

// A failed LINDEX goes through the fault classification like every read: a
// Redis error is flashed, a lost connection is left to the resilience layer
// (it is not also flashed as a read failure).
func TestEDIT3_AFailedItemCheckIsClassified(t *testing.T) {
	m, f, _ := openEdit(t, abcd(), 200, 30)
	f.Script("LINDEX", executor.Reply{Err: errors.New("ERR wrong kind of thing")}, 0)
	m1 := press(t, m, "d")
	if hasDialog(m1) || !strings.Contains(screen(m1), "ERR wrong kind of thing") {
		t.Errorf("a Redis error is not flashed:\n%s", screen(m1))
	}
	f.Script("LINDEX", executor.Reply{Err: refused()}, 0)
	m2 := press(t, m, "d")
	if hasDialog(m2) || strings.Contains(topLine(m2), "refused") {
		t.Errorf("a lost connection is flashed as a read failure:\n%s", topLine(m2))
	}
}

// ZADD XX answers 0 for a member that is gone and for one whose score did not
// change, so the reply cannot tell them apart (CH would not either: the new
// score can equal the old one). ZSCORE before the write can: a member that is
// gone stops the write, and nothing is sent.
func TestEDIT3_AZSetMemberThatWentBeforeYIsNotWritten(t *testing.T) {
	d := board()
	m, f, _ := openEdit(t, d, 200, 30)
	m = press(t, m, "e", "backspace", "9", "enter")
	d.ZSets["board"] = d.ZSets["board"][1:] // another client removed ada
	n := len(f.Records())
	m = press(t, m, "y")
	if got := elemWrites(f, n); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
	if !strings.Contains(screen(m), "member gone, nothing changed") {
		t.Errorf("no message:\n%s", screen(m))
	}
}
