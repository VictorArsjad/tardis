package app_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

func listDB(items ...string) *db {
	return &db{
		Names: []string{"jobs"},
		Lists: map[string][]string{"jobs": items},
		TTLs:  map[string]int64{"jobs": 7200},
	}
}

func zsetDB(ms ...testkit.ZMember) *db {
	return &db{
		Names: []string{"board"},
		ZSets: map[string][]testkit.ZMember{"board": ms},
		TTLs:  map[string]int64{"board": 7200},
	}
}

func bigList(n int) *db {
	items := make([]string, n)
	for i := range items {
		items[i] = fmt.Sprintf("job%05d", i)
	}
	return listDB(items...)
}

func bigZSet(n int) *db {
	ms := make([]testkit.ZMember, n)
	for i := range ms {
		ms[i] = testkit.ZMember{Member: fmt.Sprintf("p%05d", i), Score: fmt.Sprint(i * 10)}
	}
	return zsetDB(ms...)
}

func TestVIEW5_OpeningAListAsksLLENThenOneBoundedLRANGE(t *testing.T) {
	m, _, sent := openAt(t, listDB("a", "b", "c"), 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE jobs | TTL jobs | LLEN jobs | LRANGE jobs 0 999" {
		t.Errorf("Enter sent %s", got)
	}
	top, _ := borders(m)
	if want := "╭─ jobs  list  LLEN 3  TTL 7200 (2h)  fmt text "; !strings.HasPrefix(top, want) {
		t.Errorf("title = %q\nwant prefix %q", top, want)
	}
}

func TestVIEW5_AListShowsINDEXAndITEMColumns(t *testing.T) {
	m, _, _ := openAt(t, listDB("alpha", "beta", "gamma"), 80, 24)
	rows := bodyLines(m)
	for i, w := range []string{"INDEX  ITEM", "0      alpha", "1      beta", "2      gamma"} {
		if rows[i] != w {
			t.Errorf("row %d = %q, want %q\n%s", i, rows[i], w, screen(m))
		}
	}
}

func TestVIEW5_MReplacesTheListWindowAndTheTitleSaysWhichRows(t *testing.T) {
	m, f, _ := openAt(t, bigList(2500), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "LLEN 2500  rows 1–1000  TTL") {
		t.Errorf("title = %q", top)
	}
	n := len(f.Records())
	m = press(t, m, "m")
	if got := sentIn(f, n); got != "LRANGE jobs 1000 1999" {
		t.Errorf("m sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "LLEN 2500  rows 1001–2000  TTL") {
		t.Errorf("title = %q", top)
	}
	// Replaced, not appended: the rows of the first window are gone, and the
	// first row is the real index 1000.
	if !hasCells(m, "1000", "job01000") || hasCells(m, "0", "job00000") || strings.Contains(screen(m), "job00999") {
		t.Errorf("after m:\n%s", screen(m))
	}
	m = press(t, m, "G")
	if !hasCells(m, "1999", "job01999") {
		t.Errorf("G:\n%s", screen(m))
	}
}

func TestVIEW5_MAtTheEndOfAListSaysSo(t *testing.T) {
	m, _, _ := openAt(t, bigList(1200), 80, 24)
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, "rows 1001–1200") {
		t.Errorf("title = %q", top)
	}
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, "end of value") {
		t.Errorf("border = %q", top)
	}
}

func TestVIEW5_AListThatShrankUnderThePagerIsEndOfValue(t *testing.T) {
	d := bigList(2500)
	m, _, _ := openAt(t, d, 80, 24)
	d.Lists["jobs"] = d.Lists["jobs"][:1000]
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, "end of value") {
		t.Errorf("border = %q", top)
	}
}

func TestVIEW5_ANeverReadsTheWholeList(t *testing.T) {
	m, f := startKeys(t, bigList(2500))
	m = press(t, m, "enter", "m", "m", "G", "g", "f", "f")
	_ = m
	for _, r := range f.Records() {
		if strings.HasPrefix(r.Display(), "LRANGE") && strings.HasSuffix(r.Display(), "-1") {
			t.Errorf("unbounded read: %s", r.Display())
		}
	}
}

func TestVIEW10_ListItemsShowEachInTheirOwnFormatAndFCyclesThem(t *testing.T) {
	m, _, _ := openAt(t, listDB(`{"a": 1}`, "plain", "\x00\xff"), 80, 24)
	if !hasCells(m, "0", `{"a":1}`) || !hasCells(m, "1", "plain") || !hasCells(m, "2", "00 ff") {
		t.Errorf("auto:\n%s", screen(m))
	}
	m = press(t, m, "f") // JSON, manual: the index stays a plain number
	if !hasCells(m, "1", "plain") {
		t.Errorf("manual JSON:\n%s", screen(m))
	}
	m = press(t, m, "f") // hex
	if !hasCells(m, "1", "70 6c 61 69 6e") {
		t.Errorf("hex:\n%s", screen(m))
	}
}

func TestVIEW7_OpeningASortedSetAsksZCARDThenOneBoundedZRANGE(t *testing.T) {
	m, _, sent := openAt(t, zsetDB(testkit.ZMember{Member: "ada", Score: "10"}), 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE board | TTL board | ZCARD board | ZRANGE board 0 999 WITHSCORES" {
		t.Errorf("Enter sent %s", got)
	}
	top, _ := borders(m)
	if want := "╭─ board  zset  ZCARD 1  TTL 7200 (2h)  fmt text "; !strings.HasPrefix(top, want) {
		t.Errorf("title = %q\nwant prefix %q", top, want)
	}
}

func TestVIEW7_AZSetShowsMEMBERAndSCOREInRankOrderWithScoresAsReturned(t *testing.T) {
	m, _, _ := openAt(t, zsetDB(
		testkit.ZMember{Member: "ada", Score: "1.5"},
		testkit.ZMember{Member: "bob", Score: "20"},
		testkit.ZMember{Member: "cy", Score: "1e+20"},
	), 80, 24)
	rows := bodyLines(m)
	for i, w := range []string{"MEMBER  SCORE", "ada       1.5", "bob        20", "cy      1e+20"} {
		if rows[i] != w {
			t.Errorf("row %d = %q, want %q\n%s", i, rows[i], w, screen(m))
		}
	}
}

func TestVIEW7_MReplacesTheZSetWindow(t *testing.T) {
	m, f, _ := openAt(t, bigZSet(2500), 80, 24)
	n := len(f.Records())
	m = press(t, m, "m")
	if got := sentIn(f, n); got != "ZRANGE board 1000 1999 WITHSCORES" {
		t.Errorf("m sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "ZCARD 2500  rows 1001–2000") {
		t.Errorf("title = %q", top)
	}
	if !hasCells(m, "p01000", "10000") || strings.Contains(screen(m), "p00999") {
		t.Errorf("after m:\n%s", screen(m))
	}
}

func TestVIEW7_NeverAnUnboundedRangeOrAScan(t *testing.T) {
	m, f := startKeys(t, bigZSet(2500))
	m = press(t, m, "enter", "m", "m", "G")
	_ = m
	for _, r := range f.Records() {
		d := r.Display()
		if strings.HasPrefix(d, "ZSCAN") || strings.HasPrefix(d, "ZRANGE") && strings.Contains(d, " -1") {
			t.Errorf("unexpected read: %s", d)
		}
	}
}

func TestVIEW10_ZSetMembersShowEachInTheirOwnFormat(t *testing.T) {
	m, _, _ := openAt(t, zsetDB(testkit.ZMember{Member: `{"id": 7}`, Score: "1"}, testkit.ZMember{Member: "plain", Score: "2"}), 80, 24)
	if !hasCells(m, `{"id":7}`, "1") || !hasCells(m, "plain", "2") {
		t.Errorf("auto:\n%s", screen(m))
	}
}

func TestVIEW12_AListOrZSetThatVanishedBetweenTheSizeAndTheReadIsGone(t *testing.T) {
	for name, d := range map[string]*db{"list": listDB("a"), "zset": zsetDB(testkit.ZMember{Member: "a", Score: "1"})} {
		m, f := startKeys(t, d)
		f.ScriptFunc("LRANGE", emptyReply)
		f.ScriptFunc("ZRANGE", emptyReply)
		m = press(t, m, "enter")
		if top, _ := borders(m); !strings.Contains(top, "no longer exists") {
			t.Errorf("%s: border = %q", name, top)
		}
	}
}

func TestNFR4_AListWindowHoldsAtMostABoundedNumberOfRows(t *testing.T) {
	m, _, _ := openAt(t, bigList(50000), 80, 24)
	for range 5 {
		m = press(t, m, "m")
	}
	if top, _ := borders(m); !strings.Contains(top, "rows 5001–6000") {
		t.Errorf("title = %q", top)
	}
}

// LLEN and the read are two commands: a list that grew in between still
// yields one bounded window.
func TestVIEW2_AListThatGrewAfterLLENIsStillOneBoundedWindow(t *testing.T) {
	m, f := startKeys(t, bigList(5000))
	f.ScriptFunc("LLEN", func([]any) executor.Reply { return executor.Reply{Value: int64(3)} })
	m = press(t, m, "enter", "G")
	if !hasCells(m, "999", "job00999") || strings.Contains(screen(m), "job01000") {
		t.Errorf("window:\n%s", screen(m))
	}
	for _, r := range f.Records() {
		if strings.HasPrefix(r.Display(), "LRANGE") && !strings.HasSuffix(r.Display(), "0 999") {
			t.Errorf("read = %s", r.Display())
		}
	}
}

func emptyReply([]any) executor.Reply { return executor.Reply{Value: []any{}} }

func TestGolden_ListAndZSetViews(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	cases := map[string]*db{
		"list": listDB("send-welcome-email", `{"id": 7, "task": "resize"}`, "retry", "\x00\x01binary"),
		"zset": zsetDB(
			testkit.ZMember{Member: "ada", Score: "1520"},
			testkit.ZMember{Member: "bob", Score: "87.5"},
			testkit.ZMember{Member: "cy", Score: "-3"}),
		"list_paged": bigList(5000),
	}
	for name, d := range cases {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			t.Run(fmt.Sprintf("%s_%dx%d", name, size[0], size[1]), func(t *testing.T) {
				m, _, _ := openAt(t, d, size[0], size[1])
				if name == "list_paged" {
					m = press(t, m, "m", "j", "j")
				}
				testkit.Golden(t, fmt.Sprintf("testdata/%s_%dx%d.golden", name, size[0], size[1]), screen(m)+"\n")
			})
		}
	}
}
