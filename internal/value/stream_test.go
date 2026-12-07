package value_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/value"
)

const maxU64 = "18446744073709551615"

func TestVIEW8_IDAfterAndBeforeHandleTheEdges(t *testing.T) {
	for _, tc := range []struct {
		id, after, before string
		okAfter, okBefore bool
	}{
		{"5-3", "5-4", "5-2", true, true},
		{"5-0", "5-1", "4-" + maxU64, true, true},
		{"0-1", "0-2", "0-0", true, true},
		{"0-0", "0-1", "", true, false},
		{"7-" + maxU64, "8-0", "7-" + fmt.Sprint(uint64(1<<64-2)), true, true},
		{maxU64 + "-" + maxU64, "", maxU64 + "-" + fmt.Sprint(uint64(1<<64-2)), false, true},
		{maxU64 + "-0", maxU64 + "-1", fmt.Sprint(uint64(1<<64-2)) + "-" + maxU64, true, true},
	} {
		if got, ok := value.IDAfter(tc.id); got != tc.after || ok != tc.okAfter {
			t.Errorf("IDAfter(%s) = %q, %v; want %q, %v", tc.id, got, ok, tc.after, tc.okAfter)
		}
		if got, ok := value.IDBefore(tc.id); got != tc.before || ok != tc.okBefore {
			t.Errorf("IDBefore(%s) = %q, %v; want %q, %v", tc.id, got, ok, tc.before, tc.okBefore)
		}
	}
	for _, bad := range []string{"", "x", "1-", "-1", "1-x", "1-2-3", "99999999999999999999-0"} {
		if _, ok := value.IDAfter(bad); ok {
			t.Errorf("IDAfter(%q) accepted", bad)
		}
		if _, ok := value.IDBefore(bad); ok {
			t.Errorf("IDBefore(%q) accepted", bad)
		}
	}
}

func streamEntries(n int) []testkit.StreamEntry {
	out := make([]testkit.StreamEntry, n)
	for i := range out {
		out[i] = testkit.StreamEntry{ID: fmt.Sprintf("%d-0", 1000+i), Fields: []testkit.Field{{Name: "n", Value: fmt.Sprint(i)}}}
	}
	return out
}

func streamKS(es ...testkit.StreamEntry) *testkit.Keyspace {
	return &testkit.Keyspace{Names: []string{"s"}, Streams: map[string][]testkit.StreamEntry{"s": es}}
}

func firstID(t *testing.T, w value.Window) string {
	t.Helper()
	id, _ := table(t, w).Element(0, 0)
	return string(id)
}

func TestVIEW8_OpenAStreamAsksXLENThenOneBoundedXRANGEOldestFirst(t *testing.T) {
	f, ctx := setup(t, streamKS(streamEntries(3)...))
	w := open(t, ctx, f, "s").Window
	if got := strings.Join(sent(f), " | "); got != "TYPE s | TTL s | XLEN s | XRANGE s - + COUNT 100" {
		t.Errorf("sent %s", got)
	}
	tb := table(t, w)
	if strings.Join(tb.Header(), ",") != "ID,FIELDS" || w.Title() != "XLEN 3" || w.More() {
		t.Errorf("header %v title %q more %v", tb.Header(), w.Title(), w.More())
	}
	rows, _ := tb.Cells(value.Text, false)
	if rows[0][0] != "1000-0" || rows[0][1] != "n=0" || rows[2][0] != "1002-0" {
		t.Errorf("rows = %q", rows)
	}
	if o, ok := w.(value.Ordered); !ok || o.Order() != value.Oldest {
		t.Errorf("order = %v", w)
	}
}

func TestVIEW8_MContinuesAfterTheLastIDWithoutTheExclusiveSyntax(t *testing.T) {
	f, ctx := setup(t, streamKS(streamEntries(250)...))
	w := open(t, ctx, f, "s").Window
	if !w.More() || w.Title() != "XLEN 250  rows 1–100" {
		t.Fatalf("title %q more %v", w.Title(), w.More())
	}
	w2, err := w.Next(ctx, f, "s")
	if err != nil {
		t.Fatal(err)
	}
	if got := sent(f)[len(sent(f))-1]; got != "XRANGE s 1099-1 + COUNT 100" {
		t.Errorf("m sent %s", got) // the last ID shown was 1099-0; Redis 6.0 has no "("
	}
	if firstID(t, w2) != "1100-0" || w2.Title() != "XLEN 250  rows 101–200" {
		t.Errorf("second window %q starts at %s", w2.Title(), firstID(t, w2))
	}
	w3, err := w2.Next(ctx, f, "s")
	if err != nil || w3.More() || w3.Title() != "XLEN 250  rows 201–250" || firstID(t, w3) != "1200-0" {
		t.Errorf("third: %v %q", err, w3.Title())
	}
	if _, err := w3.Next(ctx, f, "s"); !errors.Is(err, value.ErrEnd) {
		t.Errorf("past the end: %v", err)
	}
}

func TestVIEW8_NewestFirstStartsAtTheEndAndPagesBackwards(t *testing.T) {
	f, ctx := setup(t, streamKS(streamEntries(150)...))
	oldest := open(t, ctx, f, "s").Window
	w, err := oldest.(value.Ordered).Reorder(ctx, f, "s")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sent(f)[4:], " | "); got != "XLEN s | XREVRANGE s + - COUNT 100" {
		t.Errorf("sent %s", got)
	}
	if w.(value.Ordered).Order() != value.Newest || firstID(t, w) != "1149-0" || !w.More() {
		t.Errorf("newest window starts at %s", firstID(t, w))
	}
	w2, err := w.Next(ctx, f, "s")
	if err != nil {
		t.Fatal(err)
	}
	if got := sent(f)[len(sent(f))-1]; got != "XREVRANGE s 1049-"+maxU64+" - COUNT 100" {
		t.Errorf("m sent %s, want the ID before the last one shown (1050-0)", got)
	}
	if firstID(t, w2) != "1049-0" || w2.More() || w2.Title() != "XLEN 150  rows 101–150" {
		t.Errorf("second window %q starts at %s", w2.Title(), firstID(t, w2))
	}
	back, err := w2.(value.Ordered).Reorder(ctx, f, "s")
	if err != nil || back.(value.Ordered).Order() != value.Oldest || firstID(t, back) != "1000-0" {
		t.Errorf("toggling back: %v", err)
	}
}

func TestVIEW8_IDsAtTheEdgesOfTheIDSpaceEndThePaging(t *testing.T) {
	ks := streamKS(testkit.StreamEntry{ID: "0-0"}, testkit.StreamEntry{ID: "0-1"})
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "s").Window
	n, _ := w.(value.Ordered).Reorder(ctx, f, "s") // newest first: 0-1, 0-0
	if len(cellsOf(t, n)) != 2 || n.More() {
		t.Errorf("window = %q more=%v", n.Title(), n.More())
	}
	// a full window that ends on 0-0 has nothing after it, and asks for nothing
	es := make([]testkit.StreamEntry, 0, 100)
	for i := 99; i >= 0; i-- {
		es = append(es, testkit.StreamEntry{ID: fmt.Sprintf("0-%d", 99-i)})
	}
	f, ctx = setup(t, streamKS(es...))
	n, _ = open(t, ctx, f, "s").Window.(value.Ordered).Reorder(ctx, f, "s")
	before := len(sent(f))
	if _, err := n.Next(ctx, f, "s"); err != nil && !errors.Is(err, value.ErrEnd) {
		t.Fatal(err)
	}
	for _, c := range sent(f)[before:] {
		if strings.HasPrefix(c, "XREVRANGE") {
			t.Errorf("asked past 0-0: %s", c)
		}
	}
}

func cellsOf(t *testing.T, w value.Window) [][]string {
	t.Helper()
	rows, _ := table(t, w).Cells(value.Text, false)
	return rows
}

func TestVIEW8_FieldsShowPerValueFormatsJoinedByTwoSpaces(t *testing.T) {
	ks := streamKS(testkit.StreamEntry{ID: "1-0", Fields: []testkit.Field{
		{Name: "user", Value: "ann"},
		{Name: "doc", Value: "{\n  \"a\": 1\n}"},
		{Name: "note", Value: "a\nb"},
		{Name: "bin", Value: "\xff\x00"},
	}})
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "s").Window
	rows, _ := table(t, w).Cells(value.Text, false)
	if want := `user=ann  doc={"a":1}  note=a↵b  bin=ff 00`; rows[0][1] != want {
		t.Errorf("fields = %q, want %q", rows[0][1], want)
	}
	if id, complete := table(t, w).Element(0, 0); string(id) != "1-0" || !complete {
		t.Errorf("Element(0,0) = %q %v", id, complete)
	}
}

func TestVIEW2_AWindowOfBigEntriesStopsAtTheByteBudgetAndMContinuesFromTheLastKept(t *testing.T) {
	es := make([]testkit.StreamEntry, 100)
	for i := range es {
		es[i] = testkit.StreamEntry{ID: fmt.Sprintf("%d-0", i+1), Fields: []testkit.Field{{Name: "blob", Value: strings.Repeat("x", 100<<10)}}}
	}
	f, ctx := setup(t, streamKS(es...))
	w := open(t, ctx, f, "s").Window
	rows := cellsOf(t, w)
	if len(rows) >= 100 || len(rows) < 5 || !w.More() {
		t.Fatalf("kept %d rows, more=%v", len(rows), w.More())
	}
	last := rows[len(rows)-1][0]
	n, err := w.Next(ctx, f, "s")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%d-0", len(rows)+1); firstID(t, n) != want || last != fmt.Sprintf("%d-0", len(rows)) {
		t.Errorf("next starts at %s, last kept %s, want %s", firstID(t, n), last, want)
	}
	if got := sent(f)[len(sent(f))-1]; !strings.HasPrefix(got, fmt.Sprintf("XRANGE s %d-1 + COUNT ", len(rows))) {
		t.Errorf("m sent %s", got)
	}
}

func TestVIEW12_AnEmptyStreamIsAnEmptyWindowButAGoneKeyIsGone(t *testing.T) {
	f, ctx := setup(t, streamKS())
	o := open(t, ctx, f, "s")
	if o.Info.Gone() || o.Window == nil || !o.Window.Empty() || o.Window.More() {
		t.Errorf("an empty stream: %+v", o)
	}
	ks := streamKS(streamEntries(3)...)
	f, ctx = setup(t, ks)
	f.ScriptFunc("XRANGE", func([]any) executor.Reply { // deleted after XLEN
		ks.Types = map[string]string{"s": "none"}
		return executor.Reply{Value: []any{}}
	})
	if o := open(t, ctx, f, "s"); !o.Info.Gone() || o.Window != nil {
		t.Errorf("a stream that vanished after XLEN: %+v", o)
	}
}

// m on a key that was deleted after the window was read says the key is gone
// (VIEW-12), whatever the type, and never "end of value".
func TestVIEW12_MOnAKeyDeletedWhileOpenIsGoneForEveryType(t *testing.T) {
	big := func(n int) []string { return numberedItems(n) }
	for name, tc := range map[string]struct {
		ks   *testkit.Keyspace
		key  string
		gone func(ks *testkit.Keyspace)
	}{
		"string": {&testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": strings.Repeat("a", value.PageSize+10)}}, "k", func(ks *testkit.Keyspace) { delete(ks.Values, "k") }},
		"hash":   {&testkit.Keyspace{Names: []string{"k"}, Hashes: map[string][]testkit.Field{"k": fieldsN(2500)}}, "k", func(ks *testkit.Keyspace) { delete(ks.Hashes, "k") }},
		"set":    {&testkit.Keyspace{Names: []string{"k"}, Sets: map[string][]string{"k": big(2500)}}, "k", func(ks *testkit.Keyspace) { delete(ks.Sets, "k") }},
		"list":   {&testkit.Keyspace{Names: []string{"k"}, Lists: map[string][]string{"k": big(2500)}}, "k", func(ks *testkit.Keyspace) { delete(ks.Lists, "k") }},
		"zset":   {&testkit.Keyspace{Names: []string{"k"}, ZSets: map[string][]testkit.ZMember{"k": numberedMembers(2500)}}, "k", func(ks *testkit.Keyspace) { delete(ks.ZSets, "k") }},
		"stream": {&testkit.Keyspace{Names: []string{"k"}, Streams: map[string][]testkit.StreamEntry{"k": streamEntries(250)}}, "k", func(ks *testkit.Keyspace) { delete(ks.Streams, "k") }},
	} {
		t.Run(name, func(t *testing.T) {
			f, ctx := setup(t, tc.ks)
			w := open(t, ctx, f, tc.key).Window
			if !w.More() {
				t.Fatal("fixture has no second window")
			}
			tc.gone(tc.ks)
			tc.ks.Types = map[string]string{tc.key: "none"}
			if _, err := w.Next(ctx, f, tc.key); !errors.Is(err, value.ErrGone) {
				t.Errorf("m on a deleted key = %v, want ErrGone", err)
			}
		})
	}
}

func fieldsN(n int) []testkit.Field {
	out := make([]testkit.Field, n)
	for i := range out {
		out[i] = testkit.Field{Name: fmt.Sprintf("f%d", i), Value: "v"}
	}
	return out
}

// The last window of a key that still exists says "end of value", not gone.
func TestVIEW12_TheEndOfAKeyThatExistsIsTheEndNotGone(t *testing.T) {
	f, ctx := setup(t, listKS(numberedItems(1000)...)) // exactly a window: one more read finds nothing
	w := open(t, ctx, f, "l").Window
	if _, err := w.Next(ctx, f, "l"); !errors.Is(err, value.ErrEnd) {
		t.Errorf("err = %v, want ErrEnd", err)
	}
}
