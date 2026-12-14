package app_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/theme"
)

// startThemed is startKeys with a theme and a size.
func startThemed(t *testing.T, d *db, th theme.Theme, w, h int) (tea.Model, *executor.Fake) {
	t.Helper()
	f := executor.NewFake(t)
	testkit.GuardValueReads(t, f)
	installDB(f, d)
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: noTick, Theme: th})
	if c := m.Init(); c != nil {
		m, _ = run(t, m, c())
	}
	m, _ = run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	return m, f
}

func raw(m tea.Model) string { return m.View().Content }

var (
	sgrSeq = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)
	// colourSGR matches a colour parameter: 30-37, 38, 39, 40-49, 90-97, 100-107.
	colourParam = regexp.MustCompile(`^(3[0-9]|4[0-9]|9[0-7]|10[0-7]|58|59)$`)
)

func colourCodes(s string) []string {
	var bad []string
	for _, m := range sgrSeq.FindAllStringSubmatch(s, -1) {
		for _, p := range strings.Split(strings.ReplaceAll(m[1], ":", ";"), ";") {
			if colourParam.MatchString(p) {
				bad = append(bad, fmt.Sprintf("%q", m[0]))
				break
			}
		}
	}
	return bad
}

func hasAttr(s, attr string) bool {
	for _, m := range sgrSeq.FindAllStringSubmatch(s, -1) {
		for _, p := range strings.Split(m[1], ";") {
			if p == attr {
				return true
			}
		}
	}
	return false
}

func keysDB() *db {
	return &db{
		Names: []string{"session:1042", "user:1042", "queue:jobs", "stats:json"},
		Types: map[string]string{"user:1042": "hash", "queue:jobs": "list"},
		TTLs:  map[string]int64{"session:1042": 7200, "user:1042": 45},
	}
}

// screens drives the app through every kind of screen that has a selection or
// a style: keys list, value pane, help, log, confirm dialog, and a flash.
func screens(t *testing.T, th theme.Theme, w, h int) map[string]tea.Model {
	t.Helper()
	out := map[string]tea.Model{}
	m, _ := startThemed(t, keysDB(), th, w, h)
	out["keys"] = m
	out["help"] = press(t, m, "?")
	out["log"] = press(t, m, "L")
	out["confirm"] = press(t, m, "d")
	out["flash"] = press(t, m, ":", "x", "enter")
	v, _ := startThemed(t, hashDB(profile()...), th, w, h)
	out["hash"] = press(t, v, "enter")
	return out
}

// paneScreens are the screens of the value panes, the editor and the raw pane
// (ASCII-only fixtures, apart from the control character the editor shows).
func paneScreens(t *testing.T, th theme.Theme, w, h int) map[string]tea.Model {
	t.Helper()
	open := func(d *db, keys ...string) tea.Model {
		m, _ := startThemed(t, d, th, w, h)
		return press(t, m, append([]string{"enter"}, keys...)...)
	}
	out := map[string]tea.Model{
		"list":          open(listDB("a", "b", "c")),
		"zset":          open(zsetDB(testkit.ZMember{Member: "ada", Score: "10"}, testkit.ZMember{Member: "bob", Score: "7"})),
		"stream":        open(streamDB(orders()...)),
		"stream-newest": open(streamDB(orders()...), "o"),
		"editor":        open(stringDB("hello\tworld"), "e"),
		"stream-paged":  open(bigStream(250), "m"),
		"hash-editor":   open(hashDB(profile()...), "e"),
		"hash-confirm":  open(hashDB(profile()...), "e", "x", "ctrl+s"),
	}
	out["list-delete-confirm"] = open(listDB("x", "y", "x"), "j", "d")
	out["set-edit-confirm"] = open(setDB("red", "green"), "e", "!", "ctrl+s")
	out["zset-score-prompt"] = open(zsetDB(testkit.ZMember{Member: "ada", Score: "10"}), "e")
	c, _ := startThemed(t, keysDB(), th, w, h)
	out["type-chooser"] = press(t, c, "a", "k", "enter", "j")
	r, _ := startThemed(t, keysDB(), th, w, h)
	r = rawRun(t, r, "PING")
	r = rawRun(t, r, "KEYS user:*") // refused: the pane's failure style
	out["raw"] = r
	// The guarded raw commands: the DEL rewrite, the type-back and the
	// large-read dialogs, and a rewritten read in the pane.
	g, _ := startThemed(t, keysDB(), th, w, h)
	out["guard-del"] = rawRun(t, g, "DEL a")
	out["guard-flush"] = press(t, rawRun(t, g, "FLUSHDB"), "d", "b")
	big, bf := startThemed(t, setDB("red", "green"), th, w, h)
	bf.Script("SCARD", executor.Reply{Value: int64(2500)}, 0)
	out["guard-large"] = rawRun(t, big, "SMEMBERS tags")
	sm, _ := startThemed(t, setDB("red", "green"), th, w, h)
	out["guard-rewritten"] = rawRun(t, sm, "SMEMBERS tags")
	return out
}

func TestNFR16_NoColourMeansNoColourCodesOnEveryScreen(t *testing.T) {
	// The check is not vacuous: the default theme does draw colour.
	for name, m := range screens(t, theme.Theme{}, 80, 24) {
		if name == "keys" && len(colourCodes(raw(m))) == 0 {
			t.Fatalf("default theme emits no colour at all: the test below proves nothing:\n%q", raw(m))
		}
	}
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		th := theme.Theme{NoColor: true}
		for _, set := range []map[string]tea.Model{screens(t, th, size[0], size[1]), paneScreens(t, th, size[0], size[1])} {
			for name, m := range set {
				if bad := colourCodes(raw(m)); len(bad) > 0 {
					t.Errorf("%s %v: colour codes with NoColor: %v", name, size, bad)
				}
			}
		}
	}
}

func TestAC20_WithoutColourTheSelectedRowIsReverseVideo(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		th := theme.Theme{NoColor: true}
		all := screens(t, th, size[0], size[1])
		for k, v := range paneScreens(t, th, size[0], size[1]) {
			all[k] = v
		}
		for name, m := range all {
			switch name {
			case "keys", "log", "hash", "list", "zset", "stream", "stream-newest", "editor": // the editor's cursor is reverse too
				if !hasAttr(raw(m), "7") {
					t.Errorf("%s %v: no reverse video, the selection is invisible:\n%q", name, size, raw(m))
				}
			}
		}
	}
	// The selected row is the one in reverse video, and it spans the pane.
	m, _ := startThemed(t, keysDB(), theme.Theme{NoColor: true}, 80, 24)
	m = press(t, m, "j")
	var inReverse []string
	for _, l := range strings.Split(raw(m), "\n") {
		if hasAttr(l, "7") {
			inReverse = append(inReverse, l)
		}
	}
	if len(inReverse) != 1 || !strings.Contains(inReverse[0], "user:1042") {
		t.Fatalf("want exactly the selected row (user:1042) in reverse video, got %q", inReverse)
	}
}

func TestAC20_SplitViewFocusedAndUnfocusedSelectionsDiffer(t *testing.T) {
	m, _ := startThemed(t, keysDB(), theme.Theme{NoColor: true}, 120, 40)
	focusedKeys := raw(m)
	m = press(t, m, "enter") // the value pane takes the focus; the keys list is dim
	if !hasAttr(focusedKeys, "7") {
		t.Fatalf("focused selection is not reverse video")
	}
	// The row's index comes from the plain screen; its attributes from the raw one.
	line := func(m tea.Model) string {
		plain := strings.Split(screen(m), "\n")
		for i, l := range plain {
			if strings.HasPrefix(l, "│ session:1042") {
				return strings.Split(raw(m), "\n")[i]
			}
		}
		return ""
	}
	if l := line(m); l == "" || hasAttr(l, "7") || !hasAttr(l, "4") {
		t.Errorf("an unfocused selection should be underlined, not reverse: %q", l)
	}
}

// allScreens drives every kind of screen there is to ASCII-only fixtures: the
// keys list, the value pane of each type this build opens (string, hash,
// set), help, the log (with auto hidden), the confirm and overwrite dialogs,
// the prompts, and flashes of every level, including a lost connection.
func allScreens(t *testing.T, th theme.Theme, w, h int) map[string]tea.Model {
	t.Helper()
	out := screens(t, th, w, h)
	for name, m := range paneScreens(t, th, w, h) {
		out[name] = m
	}
	k, _ := startThemed(t, keysDB(), th, w, h)
	out["string"] = press(t, k, "enter")
	s, _ := startThemed(t, setDB("red", "green", "blue"), th, w, h)
	out["set"] = press(t, s, "enter")
	out["log-auto-hidden"] = press(t, k, "L", "a")
	out["prompt"] = press(t, k, ":", "d", "b")
	out["filter"] = press(t, k, "/", "u", "s")
	out["ttl-prompt"] = press(t, k, "t", "9")
	out["error-flash"] = press(t, k, ":", "d", "b", " ", "x", "enter")
	w2, f := startThemed(t, writeDB(), th, w, h)
	out["overwrite"] = press(t, w2, "r", "s", "e", "s", "s", "i", "o", "n", ":", "9", "enter", "y")
	f.Script("SCAN", executor.Reply{Err: refused()}, 0)
	out["lost"] = press(t, w2, "ctrl+r")
	return out
}

func TestNFR5_AsciiModeDrawsOnlyAscii(t *testing.T) {
	th := theme.Theme{NoColor: true, ASCII: true}
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		for name, m := range allScreens(t, th, size[0], size[1]) {
			for i, l := range strings.Split(screen(m), "\n") {
				for _, r := range l {
					if r > 127 {
						t.Errorf("%s %v line %d has %q: %s", name, size, i, r, l)
						break
					}
				}
			}
		}
	}
}

func TestNFR5_AsciiBordersAndWidthsMatchUnicode(t *testing.T) {
	// The ASCII screen is the Unicode one with each rune swapped: same line
	// count, and every line the same width (no column moves).
	u, _ := startThemed(t, keysDB(), theme.Theme{NoColor: true}, 80, 24)
	a, _ := startThemed(t, keysDB(), theme.Theme{NoColor: true, ASCII: true}, 80, 24)
	ul, al := strings.Split(screen(u), "\n"), strings.Split(screen(a), "\n")
	if len(ul) != len(al) {
		t.Fatalf("line counts differ: %d vs %d", len(ul), len(al))
	}
	for i := range ul[:len(ul)-1] { // not the command bar: ok and ERR are wider than ✓ and ✗
		if len([]rune(ul[i])) != len([]rune(al[i])) {
			t.Errorf("line %d width differs:\n%s\n%s", i, ul[i], al[i])
		}
	}
	lines := al
	if !strings.HasPrefix(lines[3], "+- KEYS") || !strings.HasPrefix(lines[len(lines)-3], "+---") || !strings.HasPrefix(lines[4], "|") {
		t.Errorf("ASCII frame:\n%s", screen(a))
	}
}

func TestNFR5_NoLocaleVariablesKeepUnicodeBorders(t *testing.T) {
	th := theme.Detect(map[string]string{"TERM": "xterm-256color"}) // a pod: TERM set, no LANG
	m, _ := startThemed(t, keysDB(), th, 80, 24)
	if !strings.Contains(screen(m), "╭") {
		t.Errorf("a missing locale must not force ASCII borders:\n%s", screen(m))
	}
}

// Goldens: the keys list and a value pane with NO_COLOR, and in ASCII mode.
func TestGolden_NoColourAndAscii(t *testing.T) {
	modes := map[string]theme.Theme{
		"nocolor": {NoColor: true},
		"ascii":   {NoColor: true, ASCII: true},
	}
	for mode, th := range modes {
		for _, size := range [][2]int{{80, 24}, {120, 40}} {
			t.Run(fmt.Sprintf("%s_%dx%d", mode, size[0], size[1]), func(t *testing.T) {
				m, _ := startThemed(t, keysDB(), th, size[0], size[1])
				m = press(t, m, "j")
				testkit.Golden(t, fmt.Sprintf("testdata/keys_%s_%dx%d.golden", mode, size[0], size[1]), screen(m)+"\n")
				v, _ := startThemed(t, hashDB(profile()...), th, size[0], size[1])
				v = press(t, v, "enter", "j")
				testkit.Golden(t, fmt.Sprintf("testdata/hash_%s_%dx%d.golden", mode, size[0], size[1]), screen(v)+"\n")
			})
		}
	}
}
