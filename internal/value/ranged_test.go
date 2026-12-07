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

func listKS(items ...string) *testkit.Keyspace {
	return &testkit.Keyspace{Names: []string{"l"}, Lists: map[string][]string{"l": items}}
}

func zsetKS(ms ...testkit.ZMember) *testkit.Keyspace {
	return &testkit.Keyspace{Names: []string{"z"}, ZSets: map[string][]testkit.ZMember{"z": ms}}
}

func numberedItems(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("item%d", i)
	}
	return out
}

func numberedMembers(n int) []testkit.ZMember {
	out := make([]testkit.ZMember, n)
	for i := range out {
		out[i] = testkit.ZMember{Member: fmt.Sprintf("m%d", i), Score: fmt.Sprint(i)}
	}
	return out
}

func cells(t *testing.T, tb value.Table) [][]string {
	t.Helper()
	rows, _ := tb.Cells(value.Text, false)
	for _, r := range rows {
		for i := range r {
			r[i] = strings.TrimSpace(r[i])
		}
	}
	return rows
}

func TestVIEW5_OpenAListAsksLLENThenOneBoundedLRANGE(t *testing.T) {
	f, ctx := setup(t, listKS(numberedItems(3)...))
	w := open(t, ctx, f, "l").Window
	if got := strings.Join(sent(f), " | "); got != "TYPE l | TTL l | LLEN l | LRANGE l 0 999" {
		t.Errorf("sent %s", got)
	}
	tb := table(t, w)
	if got := tb.Header(); strings.Join(got, ",") != "INDEX,ITEM" {
		t.Errorf("header = %v", got)
	}
	if w.Title() != "LLEN 3" || w.More() || w.Empty() {
		t.Errorf("title = %q more=%v", w.Title(), w.More())
	}
	rows := cells(t, tb)
	if len(rows) != 3 || rows[2][0] != "2" || rows[2][1] != "item2" {
		t.Errorf("rows = %v", rows)
	}
}

func TestVIEW5_MReplacesTheWindowWithTheNextRangeAndIndexesAreReal(t *testing.T) {
	f, ctx := setup(t, listKS(numberedItems(2500)...))
	w := open(t, ctx, f, "l").Window
	if !w.More() || w.Title() != "LLEN 2500  rows 1–1000" {
		t.Fatalf("first = %q more=%v", w.Title(), w.More())
	}
	w2, err := w.Next(ctx, f, "l")
	if err != nil {
		t.Fatal(err)
	}
	tb := table(t, w2)
	rows := cells(t, tb)
	if len(rows) != 1000 || rows[0][0] != "1000" || rows[0][1] != "item1000" {
		t.Errorf("second window = %d rows, first %v", len(rows), rows[0])
	}
	if raw, ok := tb.Element(0, 0); string(raw) != "1000" || !ok {
		t.Errorf("INDEX element = %q %v", raw, ok)
	}
	w3, _ := w2.Next(ctx, f, "l")
	if w3.Title() != "LLEN 2500  rows 2001–2500" || w3.More() {
		t.Errorf("last = %q more=%v", w3.Title(), w3.More())
	}
	var cmds []string
	for _, c := range sent(f) {
		if strings.HasPrefix(c, "LRANGE") {
			cmds = append(cmds, c)
		}
	}
	if got := strings.Join(cmds, " | "); got != "LRANGE l 0 999 | LRANGE l 1000 1999 | LRANGE l 2000 2999" {
		t.Errorf("ranges = %s", got)
	}
}

func TestVIEW5_AListThatShrankPastTheEndIsEndOfValue(t *testing.T) {
	ks := listKS(numberedItems(2500)...)
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "l").Window
	ks.Lists["l"] = ks.Lists["l"][:1000]
	n, err := w.Next(ctx, f, "l")
	if !errors.Is(err, value.ErrEnd) || n.More() {
		t.Errorf("err = %v, more = %v", err, n.More())
	}
	if n.Title() != "LLEN 2500" { // the window it still holds, now known to be the last
		t.Errorf("title = %q", n.Title())
	}
}

func TestVIEW5_AnEmptyFirstWindowWhileLLENSaysSomethingIsGone(t *testing.T) {
	ks := listKS(numberedItems(3)...)
	f, ctx := setup(t, ks)
	f.ScriptFunc("LRANGE", func([]any) executor.Reply { return executor.Reply{Value: []any{}} })
	if o := open(t, ctx, f, "l"); !o.Info.Gone() || o.Window != nil {
		t.Errorf("opened = %+v", o)
	}
}

// A window ends at the byte budget; the next one starts at the element after
// the last one it kept, and asks for fewer once elements are big.
func TestVIEW5_AWindowOfHugeItemsStopsAtTheBudgetAndMContinuesFromTheRightIndex(t *testing.T) {
	big := strings.Repeat("x", 600<<10)
	ks := listKS(big, big, big, big, "tail")
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "l").Window
	if w.Title() != "LLEN 5  rows 1–1" || !w.More() {
		t.Fatalf("first = %q more=%v", w.Title(), w.More())
	}
	w2, err := w.Next(ctx, f, "l")
	if err != nil {
		t.Fatal(err)
	}
	if w2.Title() != "LLEN 5  rows 2–2" {
		t.Errorf("second = %q", w2.Title())
	}
	rows := cells(t, table(t, w2))
	if rows[0][0] != "1" {
		t.Errorf("second window starts at index %s", rows[0][0])
	}
	var cmds []string
	for _, c := range sent(f) {
		if strings.HasPrefix(c, "LRANGE") {
			cmds = append(cmds, c)
		}
	}
	if got := strings.Join(cmds, " | "); got != "LRANGE l 0 999 | LRANGE l 1 100" {
		t.Errorf("ranges = %s", got)
	}
}

func TestVIEW10_ListItemsAreDetectedOneByOneAndIndexIsNeverFormatted(t *testing.T) {
	f, ctx := setup(t, listKS(`{"a":1}`, "plain", "\x00\xff"))
	tb := table(t, open(t, ctx, f, "l").Window)
	rows := cells(t, tb)
	if rows[0][1] != `{"a":1}` || rows[1][1] != "plain" || rows[2][1] != "00 ff" {
		t.Errorf("auto rows = %v", rows)
	}
	hex, _ := tb.Cells(value.Hex, true)
	if got := strings.TrimSpace(hex[1][0]); got != "1" {
		t.Errorf("INDEX in hex = %q", got)
	}
	if got := strings.TrimSpace(hex[1][1]); got != "70 6c 61 69 6e" {
		t.Errorf("ITEM in hex = %q", got)
	}
}

func TestVIEW5_ListIndexesLineUpOnTheRight(t *testing.T) {
	f, ctx := setup(t, listKS(numberedItems(11)...))
	rows, _ := table(t, open(t, ctx, f, "l").Window).Cells(value.Text, false)
	if rows[0][0] != " 0" || rows[10][0] != "10" {
		t.Errorf("indexes = %q .. %q", rows[0][0], rows[10][0])
	}
}

func TestVIEW5_ListElementIsRawAndCompleteOnlyUpToTheCap(t *testing.T) {
	long := strings.Repeat("é", 4096) // 8 KB
	f, ctx := setup(t, listKS("short", long))
	tb := table(t, open(t, ctx, f, "l").Window)
	if raw, ok := tb.Element(0, 1); string(raw) != "short" || !ok {
		t.Errorf("short = %q %v", raw, ok)
	}
	if raw, ok := tb.Element(1, 1); ok || len(raw) >= len(long) {
		t.Errorf("long item: %d bytes complete=%v", len(raw), ok)
	}
}

func TestVIEW7_OpenASortedSetAsksZCARDThenOneBoundedZRANGE(t *testing.T) {
	f, ctx := setup(t, zsetKS(numberedMembers(3)...))
	w := open(t, ctx, f, "z").Window
	if got := strings.Join(sent(f), " | "); got != "TYPE z | TTL z | ZCARD z | ZRANGE z 0 999 WITHSCORES" {
		t.Errorf("sent %s", got)
	}
	tb := table(t, w)
	if strings.Join(tb.Header(), ",") != "MEMBER,SCORE" || w.Title() != "ZCARD 3" {
		t.Errorf("header %v title %q", tb.Header(), w.Title())
	}
	if rows := cells(t, tb); len(rows) != 3 || rows[1][0] != "m1" || rows[1][1] != "1" {
		t.Errorf("rows = %v", rows)
	}
}

func TestVIEW7_ScoresAreShownAsTheServerWroteThemAndLineUp(t *testing.T) {
	f, ctx := setup(t, zsetKS(
		testkit.ZMember{Member: "a", Score: "1.1000000000000001"},
		testkit.ZMember{Member: "b", Score: "-inf"},
		testkit.ZMember{Member: "c", Score: "1e+20"},
		testkit.ZMember{Member: "d", Score: "3"}))
	rows, _ := table(t, open(t, ctx, f, "z").Window).Cells(value.Text, false)
	want := []string{"1.1000000000000001", "-inf", "1e+20", "3"}
	for i, w := range want {
		if got := rows[i][1]; strings.TrimSpace(got) != w || !strings.HasSuffix(got, w) || len(got) != len(rows[0][1]) {
			t.Errorf("score %d = %q, want %q right-aligned to %d", i, got, w, len(rows[0][1]))
		}
	}
}

// Over RESP3 the reply is a list of [member, double] pairs.
func TestVIEW7_PairsRepliesAreReadToo(t *testing.T) {
	ks := zsetKS(testkit.ZMember{Member: "a", Score: "1.5"}, testkit.ZMember{Member: "b", Score: "inf"})
	ks.ZPairs = true
	f, ctx := setup(t, ks)
	f.ScriptFunc("ZRANGE", func([]any) executor.Reply {
		return executor.Reply{Value: []any{[]any{"a", 1.5}, []any{"b", posInf()}, []any{"c", 1e20}}}
	})
	rows := cells(t, table(t, open(t, ctx, f, "z").Window))
	if rows[0][1] != "1.5" || rows[1][1] != "inf" || rows[2][1] != "1e+20" { // the fallback: approximate
		t.Errorf("rows = %v", rows)
	}
}

func TestVIEW7_MReplacesTheWindowAndTheMemberIsWholeAndComplete(t *testing.T) {
	ms := numberedMembers(2500)
	ms[1000].Member = strings.Repeat("m", 10<<10)
	f, ctx := setup(t, zsetKS(ms...))
	w := open(t, ctx, f, "z").Window
	w2, err := w.Next(ctx, f, "z")
	if err != nil {
		t.Fatal(err)
	}
	if w2.Title() != "ZCARD 2500  rows 1001–2000" {
		t.Errorf("title = %q", w2.Title())
	}
	if raw, ok := table(t, w2).Element(0, 0); len(raw) != 10<<10 || !ok {
		t.Errorf("member = %d bytes complete=%v", len(raw), ok)
	}
	var last string
	for _, c := range sent(f) {
		last = c
	}
	if last != "ZRANGE z 1000 1999 WITHSCORES" {
		t.Errorf("last = %s", last)
	}
}

func TestVIEW7_AnEmptyFirstWindowIsGoneAndAnEmptyLaterOneIsTheEnd(t *testing.T) {
	ks := zsetKS(numberedMembers(1500)...)
	f, ctx := setup(t, ks)
	w := open(t, ctx, f, "z").Window
	ks.ZSets["z"] = ks.ZSets["z"][:1000]
	if _, err := w.Next(ctx, f, "z"); !errors.Is(err, value.ErrEnd) {
		t.Errorf("err = %v", err)
	}
	f.ScriptFunc("ZRANGE", func([]any) executor.Reply { return executor.Reply{Value: []any{}} })
	if o := open(t, ctx, f, "z"); !o.Info.Gone() {
		t.Errorf("opened = %+v", o)
	}
}

func TestVIEW10_ZSetMembersAreDetectedPerMemberAndScoresNever(t *testing.T) {
	f, ctx := setup(t, zsetKS(
		testkit.ZMember{Member: `{"id":1}`, Score: "1"},
		testkit.ZMember{Member: "plain", Score: "2"}))
	tb := table(t, open(t, ctx, f, "z").Window)
	hex, _ := tb.Cells(value.Hex, true)
	if strings.TrimSpace(hex[0][0]) != "7b 22 69 64 22 3a 31 7d" || strings.TrimSpace(hex[0][1]) != "1" {
		t.Errorf("hex row = %q", hex[0])
	}
	auto := cells(t, tb)
	if auto[0][0] != `{"id":1}` {
		t.Errorf("auto = %v", auto)
	}
}

func posInf() float64 { var z float64; return 1 / z }

// A list of exactly one window's worth cannot be told from a longer one by
// what came back: m is offered, and finds the end.
func TestVIEW5_AnExactMultipleListCostsOneEndOfValuePress(t *testing.T) {
	f, ctx := setup(t, listKS(numberedItems(1000)...))
	w := open(t, ctx, f, "l").Window
	if !w.More() {
		t.Fatal("a full window offers m")
	}
	if _, err := w.Next(ctx, f, "l"); !errors.Is(err, value.ErrEnd) {
		t.Errorf("err = %v", err)
	}
}

// The byte budget applies to a sorted set too: the window keeps what fits,
// and the next one starts at the member after the last one kept.
func TestVIEW7_AZSetWindowOfHugeMembersStopsAtTheBudgetAndMContinuesFromTheRightRank(t *testing.T) {
	big := strings.Repeat("m", 600<<10)
	f, ctx := setup(t, zsetKS(
		testkit.ZMember{Member: "a" + big, Score: "1"}, testkit.ZMember{Member: "b" + big, Score: "2"},
		testkit.ZMember{Member: "c" + big, Score: "3"}, testkit.ZMember{Member: "tail", Score: "4"}))
	w := open(t, ctx, f, "z").Window
	if w.Title() != "ZCARD 4  rows 1–1" || !w.More() {
		t.Fatalf("first = %q more=%v", w.Title(), w.More())
	}
	w2, err := w.Next(ctx, f, "z")
	if err != nil {
		t.Fatal(err)
	}
	rows := cells(t, table(t, w2))
	if w2.Title() != "ZCARD 4  rows 2–2" || rows[0][1] != "2" {
		t.Errorf("second = %q %v", w2.Title(), rows[0][1])
	}
	var reads []string
	for _, c := range sent(f) {
		if strings.HasPrefix(c, "ZRANGE") {
			reads = append(reads, c)
		}
	}
	if got := strings.Join(reads, " | "); got != "ZRANGE z 0 999 WITHSCORES | ZRANGE z 1 100 WITHSCORES" {
		t.Errorf("reads = %s", got)
	}
}
