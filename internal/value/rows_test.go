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

func hashKS(fs ...testkit.Field) *testkit.Keyspace {
	return &testkit.Keyspace{Names: []string{"h"}, Hashes: map[string][]testkit.Field{"h": fs}}
}

func table(t *testing.T, w value.Window) value.Table {
	t.Helper()
	tb, ok := w.(value.Table)
	if !ok {
		t.Fatalf("%T is not a Table", w)
	}
	return tb
}

// A single huge value arrives whole from HSCAN (known limit), but what is
// held and drawn is bounded.
func TestVIEW4_AHugeValueIsCutToACapWhenTheWindowIsBuilt(t *testing.T) {
	huge := strings.Repeat("é", 1<<20) // 2 MB
	f, ctx := setup(t, hashKS(testkit.Field{Name: "f", Value: huge}))
	tb := table(t, open(t, ctx, f, "h").Window)
	rows, _ := tb.Cells(value.Text, false)
	if got := rows[0][1]; len(got) > 1100 || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "éé") {
		t.Errorf("cell = %d bytes, %q…", len(got), got[:min(20, len(got))])
	}
	rows, _ = tb.Cells(value.Hex, true)
	if got := rows[0][1]; !strings.HasSuffix(got, "…") || len(got) > 32*3+4 {
		t.Errorf("hex cell = %q", got)
	}
}

// The size can be stale: a key HLEN called small may have grown. The window
// stops at ~1,000 elements and the rest pages.
func TestVIEW4_AHashThatGrewAfterHLENIsStillOneWindow(t *testing.T) {
	fs := make([]testkit.Field, 3000)
	for i := range fs {
		fs[i] = testkit.Field{Name: fmt.Sprintf("f%d", i), Value: "v"}
	}
	ks := hashKS(fs...)
	f, ctx := setup(t, ks)
	f.ScriptFunc("HLEN", func([]any) executor.Reply { return executor.Reply{Value: int64(5)} })
	w := open(t, ctx, f, "h").Window
	if !w.More() || len(table(t, w).Header()) != 2 {
		t.Fatalf("window = %+v", w)
	}
	if rows, _ := table(t, w).Cells(value.Text, false); len(rows) != 1000 {
		t.Errorf("%d rows", len(rows))
	}
	if !strings.HasPrefix(w.Title(), "HLEN 5  rows 1–1000") {
		t.Errorf("title = %q", w.Title())
	}
}

func TestVIEW4_NextAtTheEndIsErrEndAndNothingIsSent(t *testing.T) {
	f, ctx := setup(t, hashKS(testkit.Field{Name: "a", Value: "1"}))
	w := open(t, ctx, f, "h").Window
	n := len(sent(f))
	got, err := w.Next(ctx, f, "h")
	if !errors.Is(err, value.ErrEnd) || got.More() || len(sent(f)) != n {
		t.Errorf("Next = %v, %v; sent %v", got, err, sent(f)[n:])
	}
}

func TestVIEW10_DetectIsTheCommonFormatOrText(t *testing.T) {
	f, ctx := setup(t, hashKS(testkit.Field{Name: "a", Value: `{"x":1}`}, testkit.Field{Name: "b", Value: `[1]`}))
	if got := open(t, ctx, f, "h").Window.Detect(); got != value.JSON {
		t.Errorf("all JSON: %v", got)
	}
	f, ctx = setup(t, hashKS(testkit.Field{Name: "a", Value: `{"x":1}`}, testkit.Field{Name: "b", Value: "plain"}))
	if got := open(t, ctx, f, "h").Window.Detect(); got != value.Text {
		t.Errorf("mixed: %v", got)
	}
}

// Tickets 15/16 act on the exact bytes of an element: a name is never cut, a
// value that was cut says so.
func TestVIEW4_ElementGivesTheExactIdentityBytesAndFlagsACutValue(t *testing.T) {
	name := strings.Repeat("n", 10<<10) + "\xff"
	val := strings.Repeat("v", 10<<10)
	f, ctx := setup(t, hashKS(testkit.Field{Name: name, Value: val}, testkit.Field{Name: "small", Value: "ok"}))
	tb := table(t, open(t, ctx, f, "h").Window)
	if raw, complete := tb.Element(0, 0); string(raw) != name || !complete {
		t.Errorf("field: %d bytes, complete=%v", len(raw), complete)
	}
	if raw, complete := tb.Element(0, 1); complete || len(raw) == 0 || len(raw) > 4<<10 || !strings.HasPrefix(val, string(raw)) {
		t.Errorf("value: %d bytes, complete=%v", len(raw), complete)
	}
	if raw, complete := tb.Element(1, 1); string(raw) != "ok" || !complete {
		t.Errorf("small value: %q, complete=%v", raw, complete)
	}
}

func TestVIEW6_ElementGivesTheExactMemberBytes(t *testing.T) {
	member := strings.Repeat("m", 10<<10)
	ks := &testkit.Keyspace{Names: []string{"s"}, Sets: map[string][]string{"s": {member, "x"}}}
	f, ctx := setup(t, ks)
	tb := table(t, open(t, ctx, f, "s").Window)
	if raw, complete := tb.Element(0, 0); string(raw) != member || !complete {
		t.Errorf("member: %d bytes, complete=%v", len(raw), complete)
	}
}

func numbered(n, valueBytes int) []testkit.Field {
	fs := make([]testkit.Field, n)
	for i := range fs {
		fs[i] = testkit.Field{Name: fmt.Sprintf("f%05d", i), Value: strings.Repeat("v", valueBytes)}
	}
	return fs
}

func scanCounts(f *executor.Fake) []string {
	var out []string
	for _, c := range sent(f) {
		if strings.HasPrefix(c, "HSCAN") {
			fields := strings.Fields(c)
			out = append(out, fields[len(fields)-1])
		}
	}
	return out
}

// A window ends at a byte budget as well as at 1,000 elements, and big
// elements make the next replies ask for fewer (COUNT 100).
func TestVIEW4_LargeElementsEndAWindowAtTheByteBudgetAndLowerCOUNT(t *testing.T) {
	ks := hashKS(numbered(3000, 2<<10)...)
	ks.ScanCap = 100 // a reply holds ~200 KB
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "h").Window
	rows, _ := table(t, w).Cells(value.Text, false)
	if len(rows) < 100 || len(rows) > 700 || !w.More() {
		t.Errorf("%d rows, more=%v: the byte budget should have ended the window", len(rows), w.More())
	}
	counts := scanCounts(f)
	if len(counts) < 2 || counts[0] != "1000" || counts[1] != "100" {
		t.Errorf("COUNTs = %v, want 1000 then 100", counts)
	}
	if _, err := w.Next(ctx, f, "h"); err != nil {
		t.Fatal(err)
	}
	if got := scanCounts(f); got[len(rows)/100+1] != "100" { // the next window starts at 100 too
		t.Errorf("COUNTs = %v", got)
	}
}

// A listpack (or intset) key answers whole, with cursor 0, whatever COUNT is:
// keep the first 1,000 rows and say so.
func TestVIEW4_AWholeKeyReplyIsCutToThe1000FirstRowsAndSaysSo(t *testing.T) {
	ks := hashKS(numbered(5000, 1)...)
	ks.Whole = true
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "h").Window
	if rows, _ := table(t, w).Cells(value.Text, false); len(rows) != 1000 || w.More() {
		t.Errorf("%d rows, more=%v", len(rows), w.More())
	}
	if c := table(t, w).Caveat(); c != (value.Caveat{Kind: value.CaveatWholeKey, Shown: 1000, Total: 5000}) {
		t.Errorf("caveat = %+v", c)
	}
	if got := w.Title(); got != "HLEN 5000  rows 1–1000" {
		t.Errorf("title = %q", got)
	}
}

func TestVIEW4_AWholeKeyReplyOfHugeElementsIsCutAtTheByteBudget(t *testing.T) {
	ks := hashKS(numbered(100, 64<<10)...) // 6.4 MB in one reply
	ks.Whole = true
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "h").Window
	rows, _ := table(t, w).Cells(value.Text, false)
	if len(rows) >= 100 || len(rows) < 10 || table(t, w).Caveat().Kind != value.CaveatWholeKey {
		t.Errorf("%d rows, caveat %+v", len(rows), table(t, w).Caveat())
	}
}

// A hashtable can answer many pages without an element: the read gives up
// after 1,000 replies instead of looping, and the window can be paged on.
func TestVIEW4_ASparseKeyEndsTheReadAfter1000RepliesWithAPageableEmptyWindow(t *testing.T) {
	ks := hashKS(numbered(3050, 1)...)
	ks.StallFrom, ks.StallUntil = 0, 1<<30
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "h").Window
	tb := table(t, w)
	if !w.Empty() || !w.More() || tb.Caveat().Kind != value.CaveatNoRows {
		t.Fatalf("empty=%v more=%v caveat=%+v", w.Empty(), w.More(), tb.Caveat())
	}
	if n := len(scanCounts(f)); n != 1000 {
		t.Errorf("%d HSCANs", n)
	}
	if _, err := w.Next(ctx, f, "h"); err != nil { // m: another 1,000 replies, still empty, still no error
		t.Errorf("Next: %v", err)
	}
}

// Rows found before the stall are a window of their own, pageable from where
// the read stopped.
func TestVIEW4_ASparseKeyAfterSomeRowsReturnsThemAndPages(t *testing.T) {
	ks := hashKS(numbered(3050, 1)...)
	ks.ScanCap = 50
	ks.StallFrom, ks.StallUntil = 100, 2500
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "h").Window
	if rows, _ := table(t, w).Cells(value.Text, false); len(rows) != 100 || !w.More() || table(t, w).Caveat().Kind != value.CaveatNone {
		t.Fatalf("%d rows, more=%v caveat=%+v", len(rows), w.More(), table(t, w).Caveat())
	}
	w, err := w.Next(ctx, f, "h") // 1,000 empty replies (cursor 100..1100)
	if err != nil || !w.Empty() || !w.More() {
		t.Fatalf("second window: empty=%v more=%v err=%v", w.Empty(), w.More(), err)
	}
	w, err = w.Next(ctx, f, "h") // cursor 1098..2098, then 2098..2500 empty, then rows
	if err != nil || w.Empty() {
		t.Fatalf("the stretch ended but the window is empty (err %v)", err)
	}
}

func TestVIEW4_AnUnexpectedSizeReplyIsAReadErrorNotAGoneKey(t *testing.T) {
	f, ctx := setup(t, hashKS(testkit.Field{Name: "a", Value: "1"}))
	f.ScriptFunc("HLEN", func([]any) executor.Reply { return executor.Reply{Value: "oops"} })
	if o, err := value.Open(ctx, f, "h"); err == nil || o.Info.Gone() {
		t.Errorf("opened = %+v, err = %v", o, err)
	}
}

func TestVIEW2_AnUnexpectedSTRLENReplyIsAReadErrorNotAGoneKey(t *testing.T) {
	f, ctx := setup(t, &testkit.Keyspace{Names: []string{"k"}, Values: map[string]string{"k": "v"}})
	f.ScriptFunc("STRLEN", func([]any) executor.Reply { return executor.Reply{Value: []any{}} })
	if o, err := value.Open(ctx, f, "k"); err == nil || o.Info.Gone() {
		t.Errorf("opened = %+v, err = %v", o, err)
	}
}

// Index finds the row of an element by its cell (ticket 16's re-find after a
// write, ticket 17's member lookups).
func TestEDIT11_IndexFindsTheRowOfAnElement(t *testing.T) {
	f, ctx := setup(t, hashKS(testkit.Field{Name: "a", Value: "1"}, testkit.Field{Name: "b\xff", Value: "2"}))
	tb := table(t, open(t, ctx, f, "h").Window)
	if row, ok := tb.Index(0, []byte("b\xff")); !ok || row != 1 {
		t.Errorf("Index b = %d, %v", row, ok)
	}
	if row, ok := tb.Index(1, []byte("1")); !ok || row != 0 {
		t.Errorf("Index by value = %d, %v", row, ok)
	}
	if _, ok := tb.Index(0, []byte("zz")); ok {
		t.Error("found an element that is not there")
	}
	if _, ok := tb.Index(0, nil); ok {
		t.Error("found nothing")
	}
}

// Offset is how many rows lie before the window: a window after m is not the first page.
func TestVIEW4_OffsetIsTheRowsBeforeTheWindow(t *testing.T) {
	fs := make([]testkit.Field, 2500)
	for i := range fs {
		fs[i] = testkit.Field{Name: fmt.Sprintf("f%05d", i), Value: "v"}
	}
	f, ctx := setup(t, hashKS(fs...))
	tb := table(t, open(t, ctx, f, "h").Window)
	if tb.Offset() != 0 {
		t.Errorf("first window offset = %d", tb.Offset())
	}
	next, err := tb.Next(ctx, f, "h")
	if err != nil {
		t.Fatal(err)
	}
	if got := table(t, next).Offset(); got != 1000 {
		t.Errorf("second window offset = %d, want 1000", got)
	}
}
