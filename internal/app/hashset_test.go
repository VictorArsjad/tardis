package app_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// hashDB is a keyspace with one hash, "user:1042", of the given fields.
func hashDB(fields ...testkit.Field) *db {
	return &db{
		Names:  []string{"user:1042"},
		Hashes: map[string][]testkit.Field{"user:1042": fields},
		TTLs:   map[string]int64{"user:1042": 7200},
	}
}

func setDB(members ...string) *db {
	return &db{
		Names: []string{"tags"},
		Sets:  map[string][]string{"tags": members},
		TTLs:  map[string]int64{"tags": 7200},
	}
}

// bigHash is n fields f00000.. with values v00000..
func bigHash(n int) *db {
	fs := make([]testkit.Field, n)
	for i := range fs {
		fs[i] = testkit.Field{Name: fmt.Sprintf("f%05d", i), Value: fmt.Sprintf("v%05d", i)}
	}
	return hashDB(fs...)
}

func profile() []testkit.Field {
	return []testkit.Field{
		{Name: "name", Value: "Ada"},
		{Name: "email", Value: "ada@example.com"},
		{Name: "plan", Value: "pro"},
		{Name: "visits", Value: "42"},
	}
}

// hasCells reports a body row whose cells (split at runs of 2+ spaces) are
// exactly want.
func hasCells(m tea.Model, want ...string) bool {
	for _, l := range bodyLines(m) {
		if strings.Join(gaps.Split(l, -1), "\x00") == strings.Join(want, "\x00") {
			return true
		}
	}
	return false
}

var gaps = regexp.MustCompile(`\s{2,}`)

func sentIn(f *executor.Fake, n int) string { return strings.Join(cmdsAfter(f, n), " | ") }

func TestVIEW4_OpeningAHashAsksHLENThenOneBoundedHSCAN(t *testing.T) {
	m, _, sent := openAt(t, hashDB(profile()...), 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE user:1042 | TTL user:1042 | HLEN user:1042 | HSCAN user:1042 0 COUNT 1000" {
		t.Errorf("Enter sent %s", got)
	}
	top, _ := borders(m)
	if want := "╭─ user:1042  hash  HLEN 4  TTL 7200 (2h)  fmt text "; !strings.HasPrefix(top, want) {
		t.Errorf("title = %q\nwant prefix %q", top, want)
	}
}

func TestVIEW4_AHashShowsFIELDAndVALUEColumns(t *testing.T) {
	m, _, _ := openAt(t, hashDB(profile()...), 80, 24)
	rows := bodyLines(m)
	want := []string{
		"FIELD   VALUE",
		"name    Ada",
		"email   ada@example.com",
		"plan    pro",
		"visits  42",
	}
	for i, w := range want {
		if rows[i] != w {
			t.Errorf("row %d = %q, want %q\n%s", i, rows[i], w, screen(m))
		}
	}
}

func TestVIEW4_NeitherHGETALLNorSMEMBERSIsEverSent(t *testing.T) {
	for name, d := range map[string]*db{"hash": bigHash(2500), "set": setDB("a", "b")} {
		m, f := startKeys(t, d)
		m = press(t, m, "enter", "f", "f", "m", "m", "G", "g")
		_ = m
		for _, r := range f.Records() {
			switch strings.ToUpper(strings.Fields(r.Display())[0]) {
			case "HGETALL", "SMEMBERS", "HVALS", "HKEYS":
				t.Errorf("%s: unbounded read sent: %s", name, r.Display())
			}
		}
	}
}

// A small hash is read to the end, however many replies that takes: a reply
// may hold fewer elements than COUNT, and the cursor is the only truth.
func TestVIEW4_ASmallHashIsScannedUntilCursorZero(t *testing.T) {
	fs := make([]testkit.Field, 7)
	for i := range fs {
		fs[i] = testkit.Field{Name: fmt.Sprintf("f%d", i), Value: "v"}
	}
	d := hashDB(fs...)
	d.ScanCap = 3
	m, f := startKeys(t, d)
	n := len(f.Records())
	m = press(t, m, "enter")
	if got := sentIn(f, n); got != "TYPE user:1042 | TTL user:1042 | HLEN user:1042 | HSCAN user:1042 0 COUNT 1000 | HSCAN user:1042 3 COUNT 1000 | HSCAN user:1042 6 COUNT 1000" {
		t.Errorf("sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "HLEN 7  ") || strings.Contains(top, "rows") {
		t.Errorf("title = %q", top)
	}
	for i := range fs {
		if !hasCells(m, fmt.Sprintf("f%d", i), "v") {
			t.Errorf("f%d missing:\n%s", i, screen(m))
		}
	}
}

func TestVIEW4_ADuplicateElementInAWindowShowsOnce(t *testing.T) {
	fs := make([]testkit.Field, 7)
	for i := range fs {
		fs[i] = testkit.Field{Name: fmt.Sprintf("f%d", i), Value: "v"}
	}
	d := hashDB(fs...)
	d.ScanCap, d.DupElems = 3, true
	m, _, _ := openAt(t, d, 80, 24)
	if n := strings.Count(screen(m), "f2 "); n != 1 {
		t.Errorf("f2 shown %d times:\n%s", n, screen(m))
	}
	if n := len(bodyLines(m)) - 1; n < 7 || !hasCells(m, "f6", "v") {
		t.Errorf("rows:\n%s", screen(m))
	}
}

func TestVIEW4_ALargeHashOpensOneWindowAndPagesWithM(t *testing.T) {
	m, f, sent := openAt(t, bigHash(2500), 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE user:1042 | TTL user:1042 | HLEN user:1042 | HSCAN user:1042 0 COUNT 1000" {
		t.Errorf("Enter sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "HLEN 2500  rows 1–1000  TTL 7200 (2h)") {
		t.Errorf("title = %q", top)
	}
	n := len(f.Records())
	m = press(t, m, "m")
	if got := sentIn(f, n); got != "HSCAN user:1042 1000 COUNT 1000" {
		t.Errorf("m sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "HLEN 2500  rows 1001–2000") {
		t.Errorf("title = %q", top)
	}
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, "HLEN 2500  rows 2001–2500") {
		t.Errorf("title = %q", top)
	}
	n = len(f.Records())
	m = press(t, m, "m")
	if got := sentIn(f, n); got != "" {
		t.Errorf("m at the end sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "end of value") {
		t.Errorf("title = %q", top)
	}
}

// A hash of exactly 1,000 fields is not paged; one more is.
func TestVIEW4_TheThresholdIs1000Fields(t *testing.T) {
	m, _, _ := openAt(t, bigHash(1000), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "HLEN 1000  TTL") {
		t.Errorf("1000 fields: title = %q", top)
	}
	m, _, _ = openAt(t, bigHash(1001), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "HLEN 1001  rows 1–1000") {
		t.Errorf("1001 fields: title = %q", top)
	}
}

// NFR-4: m replaces the window. The first row after m is the new window's
// first field and nothing of the old window is left on screen or reachable.
func TestNFR4_MReplacesTheHashWindow(t *testing.T) {
	m, _, _ := openAt(t, bigHash(2500), 80, 24)
	m = press(t, m, "m")
	rows := bodyLines(m)
	if rows[0] != "FIELD   VALUE" || rows[1] != "f01000  v01000" {
		t.Errorf("first rows after m = %q", rows[:2])
	}
	if strings.Contains(screen(m), "f00999") || strings.Contains(screen(m), "f00000") {
		t.Errorf("the first window is still there:\n%s", screen(m))
	}
	m = press(t, m, "G") // the last row of the window is the new window's
	if got := selRow(m); !strings.Contains(got, "f01999  v01999") {
		t.Errorf("G selects %q", got)
	}
	m = press(t, m, "m")
	m = press(t, m, "G")
	if got := selRow(m); !strings.Contains(got, "f02499  v02499") {
		t.Errorf("G in the last window selects %q", got)
	}
}

func selRow(m tea.Model) string {
	for _, l := range strings.Split(rawScreen(m), "\n") {
		if reverseOn.MatchString(l) {
			return l
		}
	}
	return ""
}

func TestVIEW4_JKGAndGMoveTheSelectedRowAcrossTheWindow(t *testing.T) {
	m, _, _ := openAt(t, bigHash(100), 80, 24)
	if got := selRow(m); !strings.Contains(got, "f00000") {
		t.Fatalf("first row should start selected: %q", got)
	}
	m = press(t, m, "j", "j", "k")
	if got := selRow(m); !strings.Contains(got, "f00001") {
		t.Errorf("j j k: %q", got)
	}
	m = press(t, m, "G")
	if got := selRow(m); !strings.Contains(got, "f00099") {
		t.Errorf("G: %q", got)
	}
	m = press(t, m, "g")
	if got := selRow(m); !strings.Contains(got, "f00000") {
		t.Errorf("g: %q", got)
	}
	// The selected row is full width, as in the keys list.
	m = press(t, m, "j")
	row := selRow(m)
	loc := reverseOn.FindStringIndex(row)
	if w := visibleWidth(row[loc[0]:strings.LastIndex(row, "│")]); w != 78 {
		t.Errorf("highlight spans %d cells, want 78", w)
	}
}

func TestVIEW4_ScrollingKeepsTheSelectedRowOnScreen(t *testing.T) {
	m, _, _ := openAt(t, bigHash(100), 80, 24)
	for range 40 {
		m = press(t, m, "j")
	}
	if got := selRow(m); !strings.Contains(got, "f00040") {
		t.Errorf("selected row off screen or wrong: %q", got)
	}
	if !hasLine(m, "FIELD   VALUE") {
		t.Errorf("the header scrolled away:\n%s", screen(m))
	}
}

func TestVIEW6_AMemberSetShowsMEMBERRowsWithSCARDInTheTitle(t *testing.T) {
	m, _, sent := openAt(t, setDB("red", "green", "blue"), 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE tags | TTL tags | SCARD tags | SSCAN tags 0 COUNT 1000" {
		t.Errorf("Enter sent %s", got)
	}
	if top, _ := borders(m); !strings.HasPrefix(top, "╭─ tags  set  SCARD 3  TTL 7200 (2h)  fmt text ") {
		t.Errorf("title = %q", top)
	}
	rows := bodyLines(m)
	for i, w := range []string{"MEMBER", "red", "green", "blue"} {
		if rows[i] != w {
			t.Errorf("row %d = %q, want %q", i, rows[i], w)
		}
	}
}

func TestVIEW6_ALargeSetPagesWithSSCANAndMReplacesTheWindow(t *testing.T) {
	ms := make([]string, 1500)
	for i := range ms {
		ms[i] = fmt.Sprintf("m%05d", i)
	}
	m, f, _ := openAt(t, setDB(ms...), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "SCARD 1500  rows 1–1000") {
		t.Errorf("title = %q", top)
	}
	n := len(f.Records())
	m = press(t, m, "m")
	if got := sentIn(f, n); got != "SSCAN tags 1000 COUNT 1000" {
		t.Errorf("m sent %s", got)
	}
	if rows := bodyLines(m); rows[1] != "m01000" || strings.Contains(screen(m), "m00999") {
		t.Errorf("after m:\n%s", screen(m))
	}
	if top, _ := borders(m); !strings.Contains(top, "SCARD 1500  rows 1001–1500") {
		t.Errorf("title = %q", top)
	}
}

const compactJSON = `{"id":1042,"tags":["a","b"]}`

func mixedHash() *db {
	return hashDB(
		testkit.Field{Name: "text", Value: "hello"},
		testkit.Field{Name: "json", Value: "{\n  \"id\": 1042,\n  \"tags\": [\"a\", \"b\"]\n}"},
		testkit.Field{Name: "bin", Value: "\x00\x01\xfe\xff"},
		testkit.Field{Name: "num", Value: "42"},
	)
}

// VIEW-10: each value is detected on its own; JSON shows on one line, binary
// as inline hex.
func TestVIEW10_EachValueOfAHashIsShownInItsOwnFormat(t *testing.T) {
	m, _, _ := openAt(t, mixedHash(), 80, 24)
	for _, want := range [][]string{
		{"text", "hello"},
		{"json", compactJSON},
		{"bin", "00 01 fe ff"},
		{"num", "42"},
	} {
		if !hasCells(m, want...) {
			t.Errorf("missing row %q:\n%s", want, screen(m))
		}
	}
}

func TestVIEW10_EachMemberOfASetIsShownInItsOwnFormat(t *testing.T) {
	m, _, _ := openAt(t, setDB("hello", compactJSON, "\x00\xff"), 80, 24)
	for _, want := range []string{"hello", compactJSON, "00 ff"} {
		if !hasLine(m, want) {
			t.Errorf("missing row %q:\n%s", want, screen(m))
		}
	}
}

func TestVIEW10_FCyclesTheFormatOfEveryValueInThePaneAndReadsNothing(t *testing.T) {
	m, f, _ := openAt(t, mixedHash(), 80, 24)
	n := len(f.Records())
	m = press(t, m, "f") // detected -> json
	if top, _ := borders(m); !strings.Contains(top, "fmt json") {
		t.Errorf("title = %q", top)
	}
	if !hasCells(m, "json", compactJSON) || !hasCells(m, "text", "hello") {
		t.Errorf("json: non-JSON values show as text, JSON ones compact:\n%s", screen(m))
	}
	m = press(t, m, "f") // hex
	if top, _ := borders(m); !strings.Contains(top, "fmt hex") {
		t.Errorf("title = %q", top)
	}
	if !hasCells(m, "text", "68 65 6c 6c 6f") || !hasCells(m, "num", "34 32") {
		t.Errorf("hex:\n%s", screen(m))
	}
	m = press(t, m, "f") // text
	if top, _ := borders(m); !strings.Contains(top, "fmt text") {
		t.Errorf("title = %q", top)
	}
	// Text keeps the value's own bytes: its line breaks show as ↵ on the one row.
	if !strings.Contains(screen(m), `{↵  "id": 1042,↵`) {
		t.Errorf("text:\n%s", screen(m))
	}
	if got := sentIn(f, n); got != "" {
		t.Errorf("f sent %s", got)
	}
}

func TestVIEW10_JSONOnAPaneWithNoJSONFlashes(t *testing.T) {
	m, _, _ := openAt(t, hashDB(profile()...), 80, 24)
	m = press(t, m, "f")
	if top, _ := borders(m); !strings.Contains(top, "not valid JSON") {
		t.Errorf("title = %q", top)
	}
}

// KEYS-10, VIEW-10: field names and values go through the escape step.
func TestVIEW10_ControlBytesInFieldsAndValuesAreEscaped(t *testing.T) {
	m, _, _ := openAt(t, hashDB(testkit.Field{Name: "a\x1b[2Jb\x07", Value: "x\u009by"}), 80, 24)
	out := rawScreen(m)
	for _, bad := range []string{"\x1b[2J", "\u009b", "\x07"} {
		if strings.Contains(out, bad) {
			t.Errorf("raw %q reached the screen", bad)
		}
	}
	if !strings.Contains(screen(m), `a\x1b[2Jb`) || !strings.Contains(screen(m), `x\u009by`) || !strings.Contains(screen(m), `\x07`) {
		t.Errorf("escapes not shown:\n%s", screen(m))
	}
}

func TestVIEW4_ALongFieldNameLeavesRoomForTheValue(t *testing.T) {
	long := strings.Repeat("field", 20)
	m, _, _ := openAt(t, hashDB(testkit.Field{Name: long, Value: "the-value"}), 80, 24)
	if !strings.Contains(screen(m), "the-value") {
		t.Errorf("VALUE lost its room:\n%s", screen(m))
	}
	for _, l := range strings.Split(screen(m), "\n") {
		if visibleWidth(l) > 80 {
			t.Errorf("line wider than the screen: %q", l)
		}
	}
}

func TestVIEW4_AKeyThatChangedTypeIsReadAsWhatItIsNow(t *testing.T) {
	// The list said hash; by the time of the open, the key is a set.
	d := setDB("a")
	d.Types = map[string]string{"tags": "set"}
	m, _, _ := openAt(t, d, 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "tags  set  SCARD 1") {
		t.Errorf("title = %q", top)
	}
}

func TestVIEW12_AHashThatVanishedBetweenHLENAndHSCANIsGone(t *testing.T) {
	d := hashDB(profile()...)
	m, f := startKeys(t, d)
	f.ScriptFunc("HSCAN", func([]any) executor.Reply { return executor.Reply{Value: []any{"0", []any{}}} })
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "key user:1042 no longer exists") {
		t.Errorf("border = %q", top)
	}
}

// Goldens: a hash open, a set open, a paged hash (ADR-0004).
func TestGolden_HashAndSetViews(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	cases := map[string]*db{"hash": hashDB(profile()...), "set": setDB("red", "green", "blue"), "hash_paged": bigHash(5000)}
	for name, d := range cases {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			t.Run(fmt.Sprintf("%s_%dx%d", name, size[0], size[1]), func(t *testing.T) {
				m, _, _ := openAt(t, d, size[0], size[1])
				if name == "hash_paged" {
					m = press(t, m, "m", "j", "j")
				}
				testkit.Golden(t, fmt.Sprintf("testdata/%s_%dx%d.golden", name, size[0], size[1]), screen(m)+"\n")
			})
		}
	}
}

func TestVIEW4_AWholeKeyReplyFlashesThatOnlyTheFirstRowsShow(t *testing.T) {
	d := bigHash(5000)
	d.Whole = true
	m, _, _ := openAt(t, d, 99, 24)
	if top, _ := borders(m); !strings.Contains(top, "showing the first 1000 of 5000") { // the border cuts the rest; msg_test has the whole text
		t.Errorf("border = %q", top)
	}
}

func TestVIEW4_ASparseKeyOpensEmptyWithAFlashAndMPages(t *testing.T) {
	d := bigHash(3050)
	d.StallFrom, d.StallUntil = 0, 1500
	m, f, _ := openAt(t, d, 99, 24)
	if top, _ := borders(m); !strings.Contains(top, "no elements in this stretch, press m") || strings.Contains(top, "failed") {
		t.Errorf("border = %q", top)
	}
	if !strings.Contains(screen(m), "(empty)") {
		t.Errorf("an empty window shows (empty):\n%s", screen(m))
	}
	n := len(f.Records())
	m = press(t, m, "m")
	if got := sentIn(f, n); !strings.HasPrefix(got, "HSCAN user:1042 1000 COUNT 1000") {
		t.Errorf("m sent %.60s", got)
	}
	if !hasCells(m, "f01500", "v01500") {
		t.Errorf("rows after the stretch:\n%s", screen(m))
	}
}

// The table's columns follow the pane's width: a resize lays them out again.
func TestVIEW4_AResizeLaysTheColumnsOutAgain(t *testing.T) {
	m, _, _ := openAt(t, hashDB(testkit.Field{Name: strings.Repeat("f", 50), Value: "x"}), 80, 24)
	col := func(m tea.Model) int {
		for _, l := range bodyLines(m) {
			if i := strings.Index(l, "  x"); i > 0 {
				return i
			}
		}
		return -1
	}
	narrow := col(m)
	m = resizeTo(t, m, 160, 24)
	if wide := col(m); wide <= narrow {
		t.Errorf("the FIELD column did not grow with the pane: %d then %d\n%s", narrow, wide, screen(m))
	}
}
