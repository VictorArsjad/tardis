package app_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// streamDB is a keyspace with one stream, "events", of the given entries.
func streamDB(es ...testkit.StreamEntry) *db {
	return &db{
		Names:   []string{"events"},
		Streams: map[string][]testkit.StreamEntry{"events": es},
		TTLs:    map[string]int64{"events": 7200},
	}
}

func orders() []testkit.StreamEntry {
	return []testkit.StreamEntry{
		{ID: "1700000000000-0", Fields: []testkit.Field{{Name: "user", Value: "ann"}, {Name: "action", Value: "login"}}},
		{ID: "1700000001000-0", Fields: []testkit.Field{{Name: "user", Value: "bob"}, {Name: "payload", Value: `{"amount": 12, "items": ["a", "b"]}`}}},
		{ID: "1700000002500-0", Fields: []testkit.Field{{Name: "user", Value: "ann"}, {Name: "note", Value: "two\nlines"}}},
	}
}

func bigStream(n int) *db {
	es := make([]testkit.StreamEntry, n)
	for i := range es {
		es[i] = testkit.StreamEntry{ID: fmt.Sprintf("%d-0", 1000+i), Fields: []testkit.Field{{Name: "n", Value: fmt.Sprintf("v%05d", i)}}}
	}
	return streamDB(es...)
}

func TestVIEW8_OpeningAStreamAsksXLENThenOneBoundedXRANGE(t *testing.T) {
	m, _, sent := openAt(t, streamDB(orders()...), 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE events | TTL events | XLEN events | XRANGE events - + COUNT 100" {
		t.Errorf("Enter sent %s", got)
	}
	top, _ := borders(m)
	if want := "╭─ events  stream  XLEN 3  oldest first  TTL 7200 (2h)  fmt text "; !strings.HasPrefix(top, want) {
		t.Errorf("title = %q\nwant prefix %q", top, want)
	}
	for _, want := range []string{
		"ID               FIELDS",
		`1700000000000-0  user=ann  action=login`,
		`1700000001000-0  user=bob  payload={"amount":12,"items":["a","b"]}`,
		"1700000002500-0  user=ann  note=two↵lines",
	} {
		if !hasLine(m, want) {
			t.Errorf("no row %q in:\n%s", want, screen(m))
		}
	}
}

func TestVIEW8_AStreamHasNoEditRowsAndTheKeysDoNothing(t *testing.T) {
	m, f, _ := openAt(t, streamDB(orders()...), 80, 24)
	hint, _ := bars(m)
	for _, bad := range []string{"e edit", "a add", "d delete"} {
		if strings.Contains(hint, bad) {
			t.Errorf("hint bar offers %q: %q", bad, hint)
		}
	}
	if !strings.Contains(hint, "o order") {
		t.Errorf("hint bar lacks o order: %q", hint)
	}
	n := len(f.Records())
	before := screen(m)
	m = press(t, m, "e", "a", "d")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("e, a, d sent %v", got)
	}
	if screen(m) != before {
		t.Errorf("e, a or d changed the screen:\n%s", screen(m))
	}
	m = press(t, m, "?")
	help := screen(m)
	for _, bad := range []string{"edit string", "Edit", "add element", "delete element", "Add"} {
		if strings.Contains(help, bad) {
			t.Errorf("help lists %q:\n%s", bad, help)
		}
	}
	if !strings.Contains(help, "toggle order") || !strings.Contains(help, "XRANGE key - + COUNT 100") {
		t.Errorf("help lacks the order row:\n%s", help)
	}
}

func TestVIEW8_OIsNotBoundOutsideAStream(t *testing.T) {
	m, f, _ := openAt(t, listDB("a", "b"), 80, 24)
	if hint, _ := bars(m); strings.Contains(hint, "order") {
		t.Errorf("a list offers the order key: %q", hint)
	}
	n := len(f.Records())
	press(t, m, "o")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("o sent %v on a list", got)
	}
}

func TestAC8_MPagesWithXRANGEAndTheWindowReplacesTheLastOne(t *testing.T) {
	m, f, _ := openAt(t, bigStream(250), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "XLEN 250  rows 1–100") {
		t.Fatalf("title = %q", top)
	}
	if !hasLine(m, "1000-0  n=v00000") {
		t.Errorf("first row missing:\n%s", screen(m))
	}
	n := len(f.Records())
	m = press(t, m, "m")
	if got := sentIn(f, n); got != "XRANGE events 1099-1 + COUNT 100" {
		t.Errorf("m sent %s", got)
	}
	top, _ := borders(m)
	if !strings.Contains(top, "XLEN 250  rows 101–200") {
		t.Errorf("title = %q", top)
	}
	// The first window is gone, not appended (mutation-checked: appending shows 1000-0 here).
	if hasLine(m, "1000-0  n=v00000") || !hasLine(m, "1100-0  n=v00100") {
		t.Errorf("m did not replace the window:\n%s", screen(m))
	}
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, "rows 201–250") {
		t.Errorf("title = %q", top)
	}
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, "end of value") {
		t.Errorf("past the end: %q", top)
	}
}

func TestVIEW8_OReadsFromTheStartInTheOtherOrder(t *testing.T) {
	m, f, _ := openAt(t, bigStream(250), 80, 24)
	m = press(t, m, "m")
	n := len(f.Records())
	m = press(t, m, "o")
	if got := sentIn(f, n); got != "XLEN events | XREVRANGE events + - COUNT 100" {
		t.Errorf("o sent %s", got)
	}
	top, _ := borders(m)
	if !strings.Contains(top, "XLEN 250  rows 1–100  newest first  TTL") {
		t.Errorf("title = %q", top)
	}
	if !hasLine(m, "1249-0  n=v00249") {
		t.Errorf("not newest first:\n%s", screen(m))
	}
	n = len(f.Records())
	m = press(t, m, "m")
	if got := sentIn(f, n); got != "XREVRANGE events 1149-18446744073709551615 - COUNT 100" {
		t.Errorf("m sent %s", got)
	}
	if !hasLine(m, "1149-0  n=v00149") {
		t.Errorf("second window:\n%s", screen(m))
	}
	m = press(t, m, "o")
	if top, _ := borders(m); !strings.Contains(top, "rows 1–100  oldest first") || !hasLine(m, "1000-0  n=v00000") {
		t.Errorf("toggling back: %q\n%s", top, screen(m))
	}
}

func TestVIEW8_TheSelectionMovesOverEntriesAndKeyActionsStillApply(t *testing.T) {
	m, _, _ := openAt(t, streamDB(orders()...), 80, 24)
	if row := bodyRow(m, "1700000000000-0"); !reverseOn.MatchString(row) {
		t.Errorf("first row not selected: %q", row)
	}
	m = press(t, m, "j")
	if row := bodyRow(m, "1700000001000-0"); !reverseOn.MatchString(row) {
		t.Errorf("j did not move: %q", row)
	}
	m = press(t, m, "t") // the key actions of ticket 15 still act on the key
	if hint, _ := bars(m); !strings.HasPrefix(strings.TrimSpace(hint), "TTL") {
		t.Errorf("t opened no TTL prompt: %q", hint)
	}
}

// ---- VIEW-12: a key deleted while open ------------------------------------------------

// vanishing opens each type, which has a second window, and deletes the key
// behind tardis's back.
func TestVIEW12_MOnAKeyDeletedWhileOpenFlashesAndLeavesTheList(t *testing.T) {
	for name, tc := range map[string]struct {
		d    *db
		gone func(d *db)
	}{
		"string": {&db{Names: []string{"k", "z"}, Values: map[string]string{"k": strings.Repeat("a", 70000)}}, func(d *db) { delete(d.Values, "k") }},
		"hash":   {&db{Names: []string{"k", "z"}, Hashes: map[string][]testkit.Field{"k": bigHash(2500).Hashes["user:1042"]}}, func(d *db) { delete(d.Hashes, "k") }},
		"set":    {&db{Names: []string{"k", "z"}, Sets: map[string][]string{"k": bigList(2500).Lists["jobs"]}}, func(d *db) { delete(d.Sets, "k") }},
		"list":   {&db{Names: []string{"k", "z"}, Lists: map[string][]string{"k": bigList(2500).Lists["jobs"]}}, func(d *db) { delete(d.Lists, "k") }},
		"zset":   {&db{Names: []string{"k", "z"}, ZSets: map[string][]testkit.ZMember{"k": bigZSet(2500).ZSets["board"]}}, func(d *db) { delete(d.ZSets, "k") }},
		"stream": {&db{Names: []string{"k", "z"}, Streams: map[string][]testkit.StreamEntry{"k": bigStream(250).Streams["events"]}}, func(d *db) { delete(d.Streams, "k") }},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := startKeys(t, tc.d)
			m = press(t, m, "enter")
			tc.gone(tc.d)
			tc.d.Types = map[string]string{"k": "none"}
			m = press(t, m, "m")
			top, _ := borders(m)
			if !strings.Contains(top, "key k no longer exists") || !strings.HasPrefix(top, "╭─ KEYS") {
				t.Errorf("border = %q", top)
			}
			if strings.Contains(screen(m), "end of value") {
				t.Errorf("said end of value:\n%s", screen(m))
			}
			if out := screen(m); rowWith(out, "z") == "" || strings.Contains(out, "│ k ") {
				t.Errorf("the row of k must be gone from the keys list:\n%s", out)
			}
		})
	}
}

func TestVIEW12_OOnAStreamDeletedWhileOpenFlashesAndLeavesTheList(t *testing.T) {
	d := bigStream(250)
	d.Names = []string{"events", "z"}
	m, _ := startKeys(t, d)
	m = press(t, m, "enter")
	delete(d.Streams, "events")
	d.Types = map[string]string{"events": "none"}
	m = press(t, m, "o")
	top, _ := borders(m)
	if !strings.Contains(top, "key events no longer exists") || !strings.HasPrefix(top, "╭─ KEYS") {
		t.Errorf("border = %q", top)
	}
	if rowWith(screen(m), "events") != "" && strings.Contains(rowWith(screen(m), "events"), "stream") {
		t.Errorf("the row stays:\n%s", screen(m))
	}
}

func TestVIEW12_AGoneKeyIsRemovedFromTheListAtOpenToo(t *testing.T) {
	d := &db{Names: []string{"k", "z"}, Values: map[string]string{"k": "v"}}
	m, _ := startKeys(t, d)
	d.Types = map[string]string{"k": "none"}
	m = press(t, m, "enter")
	if out := screen(m); rowWith(out, "z") == "" || strings.Contains(out, "\nk ") || strings.Contains(out, "│ k ") {
		t.Errorf("the row of k stays:\n%s", out)
	}
}

func TestVIEW12_AKeyThatExpiresRightAfterAnEXPIREIsGone(t *testing.T) {
	d := streamDB(orders()...)
	d.Names = []string{"events", "z"}
	m, f := startKeys(t, d)
	m = press(t, m, "enter")
	f.ScriptFunc("TTL", func([]any) executor.Reply { return executor.Reply{Value: int64(-2)} }) // gone by the re-read
	m = press(t, m, "t", "1", "enter", "y")
	top, _ := borders(m)
	if !strings.Contains(top, "key events no longer exists") || !strings.HasPrefix(top, "╭─ KEYS") {
		t.Errorf("border = %q\n%s", top, screen(m))
	}
}

// Goldens: a stream oldest first, newest first, and paged (ADR-0004).
func TestGolden_StreamViews(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		for name, steps := range map[string][]string{"stream_oldest": nil, "stream_newest": {"o"}, "stream_paged": {"m"}} {
			t.Run(fmt.Sprintf("%s_%dx%d", name, size[0], size[1]), func(t *testing.T) {
				d := streamDB(orders()...)
				if name == "stream_paged" {
					d = bigStream(250)
				}
				m, _, _ := openAt(t, d, size[0], size[1])
				m = press(t, m, steps...)
				testkit.Golden(t, fmt.Sprintf("testdata/%s_%dx%d.golden", name, size[0], size[1]), screen(m)+"\n")
			})
		}
	}
}

// NFR-4: paging a huge stream, both ways, only ever sends bounded reads and
// holds one window.
func TestNFR4_PagingAHugeStreamSendsOnlyBoundedReadsAndHoldsOneWindow(t *testing.T) {
	m, f, _ := openAt(t, bigStream(100_000), 80, 24)
	for range 30 {
		m = press(t, m, "m")
	}
	m = press(t, m, "o")
	for range 30 {
		m = press(t, m, "m")
	}
	reads := 0
	for _, c := range cmdsAfter(f, 0) {
		if strings.HasPrefix(c, "XRANGE ") || strings.HasPrefix(c, "XREVRANGE ") {
			reads++
			if !strings.HasSuffix(c, " COUNT 100") {
				t.Errorf("unbounded or large read: %s", c)
			}
		}
	}
	if reads < 60 {
		t.Errorf("only %d stream reads", reads)
	}
	if top, _ := borders(m); !strings.Contains(top, "rows 3001–3100  newest first") {
		t.Errorf("title = %q", top)
	}
}

// A stream with no entries exists: it opens as an empty window and o works on it.
func TestVIEW8_AnEmptyStreamShowsEmptyAndOStillToggles(t *testing.T) {
	d := streamDB()
	m, f, sent := openAt(t, d, 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE events | TTL events | XLEN events | XRANGE events - + COUNT 100 | EXISTS events" {
		t.Errorf("Enter sent %s", got)
	}
	if top, _ := borders(m); !strings.HasPrefix(top, "╭─ events  stream  XLEN 0  oldest first  TTL 7200 (2h)  fmt text ") {
		t.Errorf("title = %q", top)
	}
	if !hasLine(m, "(empty)") {
		t.Errorf("not shown as empty:\n%s", screen(m))
	}
	n := len(f.Records())
	m = press(t, m, "o")
	if got := sentIn(f, n); got != "XLEN events | XREVRANGE events + - COUNT 100 | EXISTS events" {
		t.Errorf("o sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "XLEN 0  newest first") || !hasLine(m, "(empty)") {
		t.Errorf("after o:\n%s", screen(m))
	}
	m = press(t, m, "m", "j", "k")
	if strings.Contains(screen(m), "no longer exists") {
		t.Errorf("an empty stream is not gone:\n%s", screen(m))
	}
}

// EXISTS is sent only when a read finds nothing, never while paging normally.
func TestVIEW12_PagingSendsNoEXISTSOnlyAnEmptyReadDoes(t *testing.T) {
	exists := func(f *executor.Fake, n int) int {
		c := 0
		for _, x := range cmdsAfter(f, n) {
			if strings.HasPrefix(x, "EXISTS") {
				c++
			}
		}
		return c
	}
	m, f, _ := openAt(t, bigStream(250), 80, 24)
	n := len(f.Records())
	m = press(t, m, "m", "m", "m", "o", "m")
	if got := exists(f, n); got != 0 {
		t.Errorf("paging sent %d EXISTS", got)
	}
	// A list of exactly one window: m reads once, finds nothing, and asks.
	m, f, _ = openAt(t, bigList(1000), 80, 24)
	n = len(f.Records())
	m = press(t, m, "m")
	if got := exists(f, n); got != 1 {
		t.Errorf("the empty read sent %d EXISTS, want 1", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "end of value") {
		t.Errorf("title = %q", top)
	}
}

// ---- a TTL or rename re-read that finds the key gone, with no value pane ---------------

func TestVIEW12_AKeyGoneAtTheTTLReReadLeavesTheListWithAFlashWhenNotOpen(t *testing.T) {
	d := streamDB(orders()...)
	d.Names = []string{"events", "z"}
	m, f := startKeys(t, d)
	f.ScriptFunc("TTL", func([]any) executor.Reply { return executor.Reply{Value: int64(-2)} })
	m = press(t, m, "t", "1", "enter", "y")
	top, _ := borders(m)
	if !strings.Contains(top, "key events no longer exists") {
		t.Errorf("no flash: %q", top)
	}
	if out := screen(m); strings.Contains(out, "│ events ") || rowWith(out, "z") == "" {
		t.Errorf("row not removed:\n%s", out)
	}
}

// A TTL re-read that arrives after the user switched database says nothing
// about the key of the other database.
func TestVIEW12_ATTLReReadFromBeforeADBSwitchIsDropped(t *testing.T) {
	d := streamDB(orders()...)
	d.Names = []string{"events", "z"}
	m, f := startKeys(t, d)
	f.Script("SELECT", executor.Reply{Value: "OK"}, 0)
	f.ScriptFunc("TTL", func([]any) executor.Reply { return executor.Reply{Value: int64(-2)} })
	m = press(t, m, "t", "1", "enter")
	m, cmd := pressCmd(m, "y")
	var stale []tea.Msg
	for _, wrote := range msgsOf(cmd) { // the write's outcome, which starts the TTL re-read
		var c tea.Cmd
		m, c = m.Update(wrote)
		stale = append(stale, msgsOf(c)...)
	}
	m = press(t, m, ":", "d", "b", " ", "1", "enter")
	for _, s := range stale {
		m, _ = m.Update(s)
	}
	if strings.Contains(screen(m), "no longer exists") {
		t.Errorf("a reply for db0 acted in db1:\n%s", screen(m))
	}
}
