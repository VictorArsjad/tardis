package app_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/value"
)

const sessionJSON = `{"user_id":1042,"roles":["admin","billing"],"csrf":"b7f3","created":"2024-11-18T09:12:00Z"}`

// stringDB is a keyspace with one string key, "k", opened with a single Enter.
func stringDB(v string) *db {
	return &db{Names: []string{"k"}, Values: map[string]string{"k": v}, TTLs: map[string]int64{"k": 3412}}
}

// openAt opens the first key on a w x h terminal and returns the model and
// the commands the open sent (without the SCAN and header traffic before it).
func openAt(t *testing.T, d *db, w, h int) (tea.Model, *executor.Fake, []string) {
	t.Helper()
	m, f := startKeys(t, d)
	m = resizeTo(t, m, w, h)
	n := len(f.Records())
	m = press(t, m, "enter")
	return m, f, cmdsAfter(f, n)
}

func bodyLines(m tea.Model) []string {
	var out []string
	for _, l := range strings.Split(screen(m), "\n") {
		if strings.HasPrefix(l, "│") {
			out = append(out, strings.TrimSpace(strings.Trim(l, "│")))
		}
	}
	return out
}

func hasLine(m tea.Model, want string) bool {
	for _, l := range bodyLines(m) {
		if l == want {
			return true
		}
	}
	return false
}

func TestVIEW1_EnterOnAStringAsksTypeTTLAndSizeThenReadsIt(t *testing.T) {
	m, _, sent := openAt(t, stringDB("hello"), 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE k | TTL k | STRLEN k | GETRANGE k 0 65535" {
		t.Errorf("Enter sent %s", got)
	}
	if !hasLine(m, "hello") {
		t.Errorf("the value is not shown:\n%s", screen(m))
	}
}

func TestVIEW13_TitleShowsTypeSizeTTLAndFormat(t *testing.T) {
	m, _, _ := openAt(t, stringDB(sessionJSON), 80, 24)
	top, _ := borders(m)
	want := fmt.Sprintf("╭─ k  string  STRLEN %d  TTL 3412 (56m52s)  fmt json ", len(sessionJSON))
	if !strings.HasPrefix(top, want) {
		t.Errorf("title = %q\nwant prefix %q", top, want)
	}
}

func TestVIEW13_NoTTLIsMinusOneNone(t *testing.T) {
	d := stringDB("v")
	d.TTLs = nil
	m, _, _ := openAt(t, d, 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "TTL -1 (none)  fmt text") {
		t.Errorf("title = %q", top)
	}
}

func TestVIEW13_WideTitleSitsInTheRightPane(t *testing.T) {
	m, _, _ := openAt(t, stringDB("v"), 120, 30)
	top, _ := borders(m)
	i := strings.Index(top, "┬")
	if i < 0 || !strings.Contains(top[i:], "k  string  STRLEN 1  TTL 3412 (56m52s)  fmt text") {
		t.Errorf("title = %q", top)
	}
}

func TestVIEW11_JSONOpensPrettyPrintedAndNoFormatEverWrites(t *testing.T) {
	m, f, _ := openAt(t, stringDB(sessionJSON), 80, 24)
	for _, want := range []string{"{", `"user_id": 1042,`, `"roles": [`, `"admin",`, "}"} {
		if !hasLine(m, want) {
			t.Errorf("missing line %q:\n%s", want, screen(m))
		}
	}
	// VIEW-11: whatever the format, only reads were sent.
	press(t, m, "f", "f", "f", "f", "m", "g", "G")
	for _, r := range f.Records() {
		switch strings.Fields(r.Display())[0] {
		case "SET", "APPEND", "SETRANGE", "GETSET", "SETEX", "PSETEX", "DEL", "UNLINK", "EXPIRE", "PERSIST", "RENAME":
			t.Errorf("a write was sent: %s", r.Display())
		}
	}
}

func TestVIEW10_FCyclesTextJSONHexWithTheFormatInTheTitle(t *testing.T) {
	m, f, _ := openAt(t, stringDB(sessionJSON), 80, 24)
	n := len(f.Records())
	steps := []struct{ fmtName, line string }{
		{"hex", "000000  7b 22 75 73 65 72 5f 69 64 22 3a 31 30 34 32 2c  {\"user_id\":1042,"},
		{"text", sessionJSON[:60]},
		{"json", `"user_id": 1042,`},
	}
	for _, s := range steps {
		m = press(t, m, "f")
		if top, _ := borders(m); !strings.Contains(top, "fmt "+s.fmtName) {
			t.Errorf("title = %q, want fmt %s", top, s.fmtName)
		}
		if !strings.Contains(screen(m), s.line) {
			t.Errorf("fmt %s: lacks %q:\n%s", s.fmtName, s.line, screen(m))
		}
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("f sent %v: a format is a view, not a read", got)
	}
}

func TestAC11_BinaryOpensAsHexAndASCII(t *testing.T) {
	m, _, _ := openAt(t, stringDB("\x00\x01Hi\xff"), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "fmt hex") {
		t.Errorf("title = %q", top)
	}
	if !hasLine(m, "000000  00 01 48 69 ff                                   ..Hi.") {
		t.Errorf("hex row missing:\n%s", screen(m))
	}
}

func TestAC11_JSONFormatOnATextValueShowsTheTextAndFlashes(t *testing.T) {
	m, _, _ := openAt(t, stringDB("just words"), 80, 24)
	m = press(t, m, "f") // text -> json
	if top, _ := borders(m); !strings.Contains(top, "ℹ not valid JSON") {
		t.Errorf("flash missing: %q", top)
	}
	if !hasLine(m, "just words") {
		t.Errorf("the text must stay on screen:\n%s", screen(m))
	}
}

func TestVIEW10_ALongLineWrapsInThePane(t *testing.T) {
	long := strings.Repeat("abcdefghij", 20) // 200 cells in a 78-cell pane
	m, _, _ := openAt(t, stringDB(long), 80, 24)
	rows := bodyLines(m)
	if len(rows) < 3 || strings.Join(rows[:3], "")[:200] != long {
		t.Errorf("not wrapped:\n%s", screen(m))
	}
	for _, l := range strings.Split(screen(m), "\n") {
		if visibleWidth(l) > 80 {
			t.Errorf("line wider than the screen: %q", l)
		}
	}
}

func TestVIEW10_JKScrollTheValueAndGGJumpToEnds(t *testing.T) {
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "line %03d\n", i)
	}
	m, f, _ := openAt(t, stringDB(strings.TrimSuffix(b.String(), "\n")), 80, 24)
	n := len(f.Records())
	if !hasLine(m, "line 000") || hasLine(m, "line 050") {
		t.Fatalf("first screen:\n%s", screen(m))
	}
	m = press(t, m, "j", "j")
	if hasLine(m, "line 000") || !hasLine(m, "line 002") {
		t.Errorf("after j j:\n%s", screen(m))
	}
	m = press(t, m, "k")
	if !hasLine(m, "line 001") || hasLine(m, "line 000") {
		t.Errorf("after k:\n%s", screen(m))
	}
	m = press(t, m, "G")
	if !hasLine(m, "line 099") {
		t.Errorf("G did not reach the end:\n%s", screen(m))
	}
	m = press(t, m, "j", "j") // already at the end
	if !hasLine(m, "line 099") {
		t.Errorf("j past the end lost the last line:\n%s", screen(m))
	}
	m = press(t, m, "g")
	if !hasLine(m, "line 000") {
		t.Errorf("g did not go to the top:\n%s", screen(m))
	}
	m = press(t, m, "k")
	if !hasLine(m, "line 000") {
		t.Errorf("k above the top:\n%s", screen(m))
	}
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("scrolling sent %v", got)
	}
}

func TestVIEW3_ALargeStringIsPreviewedAndMReplacesTheWindow(t *testing.T) {
	size := 2*value.PageSize + 100
	big := strings.Repeat("a", value.PageSize) + strings.Repeat("b", value.PageSize) + strings.Repeat("c", 100)
	m, f, sent := openAt(t, stringDB(big), 80, 24)
	if got := strings.Join(sent, " | "); got != "TYPE k | TTL k | STRLEN k | GETRANGE k 0 65535" {
		t.Errorf("open sent %s", got)
	}
	for _, r := range f.Records() {
		if r.Display() == "GET k" {
			t.Error("an unbounded GET was sent for a large string")
		}
	}
	if top, _ := borders(m); !strings.Contains(top, fmt.Sprintf("k  string  GETRANGE 0-65535 of %d  TTL", size)) {
		t.Errorf("title = %q", top)
	}
	n := len(f.Records())
	m = press(t, m, "m")
	if got := strings.Join(cmdsAfter(f, n), " | "); got != "GETRANGE k 65536 131071" {
		t.Errorf("m sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, fmt.Sprintf("GETRANGE 65536-131071 of %d", size)) {
		t.Errorf("title = %q", top)
	}
	if strings.Contains(screen(m), "aaaa") || !strings.Contains(screen(m), "bbbb") {
		t.Errorf("the window was not replaced:\n%s", screen(m))
	}
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, fmt.Sprintf("GETRANGE 131072-%d of %d", size-1, size)) {
		t.Errorf("last window title = %q", top)
	}
	n = len(f.Records())
	m = press(t, m, "m")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("m at the end sent %v", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "ℹ end of value") {
		t.Errorf("no end-of-value flash: %q", top)
	}
}

func TestVIEW3_MOnASmallStringSaysEndOfValue(t *testing.T) {
	m, f, _ := openAt(t, stringDB("tiny"), 80, 24)
	n := len(f.Records())
	m = press(t, m, "m")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("m sent %v", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "end of value") {
		t.Errorf("title = %q", top)
	}
}

// A window of a UTF-8 value that ends inside a rune must not open as hex.
func TestVIEW10_ACutRuneAtTheWindowEdgeStaysText(t *testing.T) {
	big := strings.Repeat("a", value.PageSize-1) + "é" + strings.Repeat("a", 50) // é straddles the edge
	m, _, _ := openAt(t, stringDB(big), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "fmt text") {
		t.Errorf("title = %q", top)
	}
	m = press(t, m, "m") // the next window starts with the second byte of é
	if top, _ := borders(m); !strings.Contains(top, "fmt text") {
		t.Errorf("second window title = %q", top)
	}
}

func TestVIEW10_APagedWindowIsDetectedOnItsOwnBytes(t *testing.T) {
	big := strings.Repeat("a", value.PageSize) + "\xff\xfe\x00"
	m, _, _ := openAt(t, stringDB(big), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "fmt text") {
		t.Errorf("first window title = %q", top)
	}
	m = press(t, m, "m")
	if top, _ := borders(m); !strings.Contains(top, "fmt hex") {
		t.Errorf("binary window title = %q", top)
	}
}

func TestVIEW10_AFormatTheUserPickedSurvivesMAndAutoDetectDoesNot(t *testing.T) {
	big := strings.Repeat("a", value.PageSize) + "\xff\xfe\x00"
	m, _, _ := openAt(t, stringDB(big), 80, 24)
	m = press(t, m, "f", "f") // hex, chosen
	m = press(t, m, "m")
	if !strings.Contains(screen(m), "010000  ff fe 00") { // the second window, in hex, at its place in the value
		t.Errorf("the chosen format was not kept:\n%s", screen(m))
	}
}

// ---- VIEW-12 and the stale list row --------------------------------------------

func TestVIEW12_AKeyGoneAtOpenFlashesAndGoesBackToTheList(t *testing.T) {
	d := &db{Names: []string{"k", "z"}, Values: map[string]string{"k": "v"}}
	m, f := startKeys(t, d)
	d.Types = map[string]string{"k": "none"} // expired after the list was loaded
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "key k no longer exists") || !strings.HasPrefix(top, "╭─ KEYS") {
		t.Errorf("border = %q", top)
	}
	if rowWith(screen(m), "z") == "" {
		t.Errorf("the keys list is not back:\n%s", screen(m))
	}
	for _, c := range cmdsAfter(f, 0) {
		if strings.HasPrefix(c, "STRLEN") || strings.HasSuffix(c, " 0 65535") {
			t.Errorf("read a gone key: %s", c)
		}
	}
}

func TestVIEW12_AKeyThatChangedTypeOpensAsTheNewType(t *testing.T) {
	d := &db{Names: []string{"k"}, Values: map[string]string{"k": "v"}}
	m, f := startKeys(t, d)
	d.Hashes = map[string][]testkit.Field{"k": {{Name: "f", Value: "v"}}}
	n := len(f.Records())
	m = press(t, m, "enter")
	if got := strings.Join(cmdsAfter(f, n), " | "); got != "TYPE k | TTL k | HLEN k | HSCAN k 0 COUNT 1000" {
		t.Errorf("sent %s", got)
	}
	if top, _ := borders(m); !strings.Contains(top, "k  hash  HLEN 1") {
		t.Errorf("not opened as a hash:\n%s", screen(m))
	}
}

func TestVIEW9_AKeyThatBecameUnsupportedFlashesInsteadOfOpening(t *testing.T) {
	d := &db{Names: []string{"k"}, Values: map[string]string{"k": "v"}}
	m, _ := startKeys(t, d)
	d.Types = map[string]string{"k": "ReJSON-RL"}
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "k has an unsupported type") || !strings.HasPrefix(top, "╭─ KEYS") {
		t.Errorf("border = %q", top)
	}
}

func TestAC9_EnterOnAnUnsupportedKeySendsNothing(t *testing.T) {
	m, f := startKeys(t, &db{Names: []string{"mod"}, Types: map[string]string{"mod": "ReJSON-RL"}})
	n := len(f.Records())
	m = press(t, m, "enter")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("Enter sent %v", got)
	}
	if rowWith(screen(m), "mod") == "" || !strings.Contains(screen(m), "unsupported type") {
		t.Errorf("did not stay on the list:\n%s", screen(m))
	}
}

func TestVIEW1_AFailedReadGoesBackWithTheError(t *testing.T) {
	m, f := startKeys(t, stringDB("v"))
	f.Script("STRLEN", executor.Reply{Err: fmt.Errorf("LOADING dataset")}, 0)
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "LOADING dataset") || !strings.HasPrefix(top, "╭─ KEYS") {
		t.Errorf("border = %q", top)
	}
}

// A reply that arrives after the user left the key (or opened another) is dropped.
func TestVIEW3_ARepliesForAKeyNoLongerShownIsDropped(t *testing.T) {
	d := &db{Names: []string{"a", "b"}, Values: map[string]string{"a": "AAA", "b": "BBB"}}
	m, _ := startKeys(t, d)
	var open tea.Cmd
	m, open = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = press(t, m, "esc")
	m = press(t, m, "j", "enter") // b opens and loads
	if !strings.Contains(screen(m), "BBB") {
		t.Fatalf("b did not open:\n%s", screen(m))
	}
	m, _ = run(t, m, open()) // the late reply for a
	if out := screen(m); strings.Contains(out, "AAA") || !strings.Contains(out, "BBB") {
		t.Errorf("a stale reply replaced the value:\n%s", out)
	}

	// And a late page after Esc does not reopen anything.
	m = press(t, m, "esc")
	m, _ = run(t, m, open())
	if !strings.Contains(screen(m), "KEY ") {
		t.Errorf("a stale reply pushed the value pane:\n%s", screen(m))
	}
}

func TestVIEW3_ALatePageAfterEscIsDropped(t *testing.T) {
	big := strings.Repeat("a", value.PageSize) + "tail"
	m, _ := startKeys(t, stringDB(big))
	m = press(t, m, "enter")
	var more tea.Cmd
	m, more = m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	m = press(t, m, "esc")
	m, _ = run(t, m, more())
	if !strings.Contains(screen(m), "KEY ") {
		t.Errorf("a late page changed the screen:\n%s", screen(m))
	}
}

func TestVIEW1_EscLeavesTheValueAndSendsNothing(t *testing.T) {
	m, f, _ := openAt(t, stringDB("v"), 80, 24)
	n := len(f.Records())
	m = press(t, m, "esc")
	if got := cmdsAfter(f, n); len(got) != 0 {
		t.Errorf("Esc sent %v", got)
	}
	if !strings.Contains(screen(m), "KEY ") {
		t.Errorf("list not back:\n%s", screen(m))
	}
}

func TestVIEW1_TheValueIsEscapedBeforeItIsDrawn(t *testing.T) {
	m, _, _ := openAt(t, stringDB("safe\x1b[2Jtext"), 80, 24)
	if strings.Contains(rawScreen(m), "\x1b[2J") {
		t.Error("a terminal escape in a value reached the screen")
	}
}

func TestVIEW1_AnEmptyStringSaysSo(t *testing.T) {
	m, _, _ := openAt(t, stringDB(""), 80, 24)
	if !strings.Contains(screen(m), "(empty)") {
		t.Errorf("screen:\n%s", screen(m))
	}
}

func TestVIEW13_HintBarOffersFormatAndMore(t *testing.T) {
	m, _, _ := openAt(t, stringDB("v"), 120, 30)
	hint := lastLines(screen(m), 2)
	for _, want := range []string{"f format", "m more", "Esc back"} {
		if !strings.Contains(hint, want) {
			t.Errorf("hint bar lacks %q: %q", want, hint)
		}
	}
}

func TestVIEW1_HelpListsTheCommandsTheKeysSend(t *testing.T) {
	m, _ := startKeys(t, stringDB("v"))
	m = press(t, m, "?")
	if row := rowWith(screen(m), "open key"); !strings.Contains(row, "TYPE, TTL, STRLEN, GETRANGE") {
		t.Errorf("Enter row = %q", row)
	}
	m = press(t, m, "esc", "enter", "?")
	out := screen(m)
	if row := rowWith(out, "cycle format"); !strings.Contains(row, "none") {
		t.Errorf("f row = %q\n%s", row, out)
	}
	if row := rowWith(out, "load more"); !strings.Contains(row, "GETRANGE key <start> <end> / HSCAN") {
		t.Errorf("m row = %q\n%s", row, out)
	}
}

// ---- goldens (ADR-0004), colour off ----------------------------------------------

func TestGolden_Value(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	paged := strings.Repeat("0123456789abcdef", value.PageSize/16) + "tail"
	cases := []struct {
		name string
		val  string
		keys []string
	}{
		{"json", sessionJSON, nil},
		{"hex", "\x00\x01binary\xff\xfe payload with \x7f bytes", nil},
		{"paged", paged, []string{"m"}},
	}
	for _, c := range cases {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			t.Run(fmt.Sprintf("%s_%dx%d", c.name, size[0], size[1]), func(t *testing.T) {
				d := &db{Names: []string{"session:9a1f"}, Values: map[string]string{"session:9a1f": c.val}, TTLs: map[string]int64{"session:9a1f": 3412}}
				m, _ := startKeys(t, d)
				m = resizeTo(t, m, size[0], size[1])
				m = press(t, m, "enter")
				m = press(t, m, c.keys...)
				testkit.Golden(t, fmt.Sprintf("testdata/value_%s_%dx%d.golden", c.name, size[0], size[1]), screen(m)+"\n")
			})
		}
	}
}

func TestVIEW10_FToJSONOnABombShowsTheTextAndSaysItIsTooBig(t *testing.T) {
	bomb := strings.Repeat("[", 9000) + strings.Repeat("]", 9000)
	m, _, _ := openAt(t, stringDB(bomb), 80, 24)
	if top, _ := borders(m); !strings.Contains(top, "fmt text") {
		t.Errorf("a bomb must open as text: %q", top)
	}
	m = press(t, m, "f")
	if top, _ := borders(m); !strings.Contains(top, "JSON too deep/large to pretty-print") {
		t.Errorf("no flash: %q", top)
	}
	if len(rawScreen(m)) > 100_000 {
		t.Errorf("the screen is %d bytes", len(rawScreen(m)))
	}
}

// json.Valid accepts raw DEL, C1 bytes and invalid UTF-8 inside strings: the
// JSON view must escape them like the text view does.
func TestVIEW10_JSONViewEscapesRawControlBytes(t *testing.T) {
	for name, raw := range map[string]string{
		"DEL and a lone 0x9b": "[\"a\x7f\x9b\"]",
		"escape sequence":     "[\"\x1b[2J\"]",
	} {
		m, _, _ := openAt(t, stringDB(raw), 80, 24)
		for i := 0; i < 3 && !strings.Contains(topOf(m), "fmt json"); i++ {
			m = press(t, m, "f") // text -> json
		}
		out := rawScreen(m)
		for _, c := range []string{"\x7f", "\x9b", "\x1b[2J", "\u0085", "\u009b"} {
			if strings.Contains(out, c) {
				t.Errorf("%s: raw %q reached the screen in fmt %s:\n%q", name, c, topOf(m), out)
			}
		}
	}
}

func topOf(m tea.Model) string { top, _ := borders(m); return top }

func TestVIEW10_TextAndJSONViewsEscapeC1AndBidiRunes(t *testing.T) {
	for name, raw := range map[string]string{
		"text": "a\u0085b\u009b[2J \u202etxt\u2028",
		"json": "[\"a\u0085b\u009b[2J \u202etxt\u2028\"]",
	} {
		m, _, _ := openAt(t, stringDB(raw), 80, 24)
		out := rawScreen(m)
		for _, c := range []string{"\u0085", "\u009b", "\u202e", "\u2028"} {
			if strings.Contains(out, c) {
				t.Errorf("%s: %U reached the screen", name, []rune(c)[0])
			}
		}
		if !strings.Contains(screen(m), `\u009b`) {
			t.Errorf("%s: the escape is not shown:\n%s", name, screen(m))
		}
	}
}

func TestVIEW12_AWindowThatComesBackEmptyFlashesGoneAndGoesBack(t *testing.T) {
	m, f := startKeys(t, stringDB(strings.Repeat("x", value.PageSize+1)))
	f.ScriptFunc("GETRANGE", func(args []any) executor.Reply {
		if fmt.Sprint(args[1]) == "k" {
			return executor.Reply{Value: ""} // the key vanished after STRLEN
		}
		return executor.Reply{Value: "abc"}
	})
	m = press(t, m, "enter")
	if top, _ := borders(m); !strings.Contains(top, "key k no longer exists") || strings.Contains(top, "--1") {
		t.Errorf("border = %q", top)
	}
	if !strings.Contains(screen(m), "KEY ") {
		t.Errorf("not back on the list:\n%s", screen(m))
	}
}

// NFR-4: memory stays flat because m replaces the window. The first row on
// screen after each m is at the new window's offset, and nothing of the old
// window is left (an m that appended would still start at 000000).
func TestNFR4_MReplacesTheWindowSoTheFirstRowIsTheNewOffset(t *testing.T) {
	big := strings.Repeat("a", value.PageSize) + strings.Repeat("b", value.PageSize) + "ccc"
	m, _, _ := openAt(t, stringDB(big), 80, 24)
	m = press(t, m, "f", "f") // text -> json (not JSON) -> hex
	if !strings.Contains(screen(m), "000000  61 61 61") {
		t.Fatalf("first window in hex:\n%s", screen(m))
	}
	m = press(t, m, "m")
	rows := bodyLines(m)
	if !strings.HasPrefix(rows[0], "010000  62 62 62") {
		t.Errorf("first row after one m = %q", rows[0])
	}
	if out := screen(m); strings.Contains(out, "000000  61") || strings.Contains(out, " 61 61 61") {
		t.Errorf("the first window is still there:\n%s", out)
	}
	m = press(t, m, "G") // the last row of the window: still the second window's
	if rows := bodyLines(m); !strings.HasPrefix(rows[len(rows)-1], "01fff0  62") {
		t.Errorf("last row of the second window = %q", rows[len(rows)-1])
	}
	m = press(t, m, "m")
	if rows := bodyLines(m); !strings.HasPrefix(rows[0], "020000  63 63 63") || rows[1] != "" {
		t.Errorf("first row after the second m = %q", rows[0])
	}
}

// The wrapped rows are cached per width: a resize wraps again, and the value
// still scrolls and draws within the new width.
func TestVIEW10_AResizeWrapsTheValueAgain(t *testing.T) {
	long := strings.Repeat("abcdefghij", 30) // 300 cells
	m, _, _ := openAt(t, stringDB(long), 80, 24)
	wrapped := func(m tea.Model) int {
		n := 0
		for _, l := range bodyLines(m) {
			if strings.HasPrefix(l, "abcdefghij") || strings.Contains(l, "abcdefghij") {
				n++
			}
		}
		return n
	}
	if n := wrapped(m); n != 4 { // 300 cells in 78-cell rows
		t.Fatalf("80 columns: %d rows hold the text:\n%s", n, screen(m))
	}
	m = resizeTo(t, m, 50, 24)
	if n := wrapped(m); n != 7 { // 300 cells in 48-cell rows
		t.Errorf("50 columns: %d rows hold the text:\n%s", n, screen(m))
	}
	for _, l := range strings.Split(screen(m), "\n") {
		if visibleWidth(l) > 50 {
			t.Errorf("line wider than the screen: %q", l)
		}
	}
	m = resizeTo(t, m, 120, 40)
	if n := wrapped(m); n != 5 { // 300 cells in the 70-cell pane minus margins (68)
		t.Errorf("120 columns: %d rows hold the text:\n%s", n, screen(m))
	}
}
