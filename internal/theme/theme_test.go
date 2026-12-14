package theme_test

import (
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	_ "github.com/VictorArsjad/tardis/internal/testkit" // defines the -update flag

	"github.com/VictorArsjad/tardis/internal/theme"
)

// The ASCII and colour decision (NFR-5, NFR-16). Table: every row is one
// environment. Unset locale variables must NOT force ASCII (ticket 22's note).
func TestNFR5_DetectDecision(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		noColor bool
		ascii   bool
	}{
		{"xterm, utf-8 locale", map[string]string{"TERM": "xterm-256color", "LANG": "en_US.UTF-8"}, false, false},
		{"xterm, no locale at all (kubectl exec)", map[string]string{"TERM": "xterm-256color"}, false, false},
		{"xterm, empty locale values", map[string]string{"TERM": "xterm", "LANG": "", "LC_ALL": ""}, false, false},
		{"TERM=dumb", map[string]string{"TERM": "dumb", "LANG": "en_US.UTF-8"}, true, true},
		{"TERM unset: unknown terminal, no colour, still Unicode", map[string]string{}, true, false},
		{"TERM empty", map[string]string{"TERM": ""}, true, false},
		{"explicit C locale", map[string]string{"TERM": "xterm", "LANG": "C"}, false, true},
		{"locale without a codeset (en_US) is not UTF-8: ASCII", map[string]string{"TERM": "xterm", "LANG": "en_US"}, false, true},
		{"explicit POSIX locale", map[string]string{"TERM": "xterm", "LC_ALL": "POSIX"}, false, true},
		{"latin-1 locale", map[string]string{"TERM": "xterm", "LANG": "en_US.ISO-8859-1"}, false, true},
		{"LC_ALL wins over LANG (ascii over utf-8)", map[string]string{"TERM": "xterm", "LC_ALL": "C", "LANG": "en_US.UTF-8"}, false, true},
		{"LC_ALL wins over LANG (utf-8 over c)", map[string]string{"TERM": "xterm", "LC_ALL": "en_US.UTF-8", "LANG": "C"}, false, false},
		{"LC_CTYPE before LANG", map[string]string{"TERM": "xterm", "LC_CTYPE": "C.UTF-8", "LANG": "C"}, false, false},
		{"utf8 spelled without dash", map[string]string{"TERM": "xterm", "LANG": "en_US.utf8"}, false, false},
		{"NO_COLOR", map[string]string{"TERM": "xterm", "NO_COLOR": "1"}, true, false},
		{"NO_COLOR empty counts as unset", map[string]string{"TERM": "xterm", "NO_COLOR": ""}, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := theme.Detect(tc.env)
			if got.NoColor != tc.noColor || got.ASCII != tc.ascii {
				t.Errorf("Detect(%v) = %+v, want NoColor=%v ASCII=%v", tc.env, got, tc.noColor, tc.ascii)
			}
		})
	}
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)

// colourParams are the SGR parameters that set a colour.
func hasColour(s string) bool {
	for _, m := range sgr.FindAllStringSubmatch(s, -1) {
		for _, p := range strings.FieldsFunc(m[1], func(r rune) bool { return r == ';' || r == ':' }) {
			switch {
			case p == "38" || p == "48" || p == "58" || p == "39" || p == "49":
				return true
			case len(p) == 2 && (p[0] == '3' || p[0] == '4' || p[0] == '9') && p[1] >= '0' && p[1] <= '7':
				return true
			}
		}
	}
	return false
}

func TestNFR16_FinishStripsColourButKeepsReverseAndBold(t *testing.T) {
	in := lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true).Render("a") +
		lipgloss.NewStyle().Background(lipgloss.Color("#ff0000")).Reverse(true).Render("b") +
		"\x1b[0;38;5;240mc\x1b[m\x1b[38:2::1:2:3md\x1b[1;4;48;2;1;2;3me\x1b[0m"
	if !hasColour(in) {
		t.Fatal("test input has no colour: the check is vacuous")
	}
	out := theme.Theme{NoColor: true}.Finish(in)
	if hasColour(out) {
		t.Errorf("colour left: %q", out)
	}
	for _, keep := range []string{"\x1b[1m", "\x1b[1;4m"} {
		if !strings.Contains(out, keep) {
			t.Errorf("lost non-colour attribute %q: %q", keep, out)
		}
	}
	if !strings.Contains(out, "7") {
		t.Errorf("reverse video lost: %q", out)
	}
	if got := (theme.Theme{}).Finish(in); got != in {
		t.Errorf("default theme must not change the screen: %q", got)
	}
}

func TestNFR5_FinishAsciiKeepsWidths(t *testing.T) {
	in := "╭─ KEYS ─┬──╮\n│ a… › ↵ █ │\n├┤┼\n╰────┴──╯┌┐└┘\nrows 1–5 a␉b␡"
	out := theme.Theme{ASCII: true}.Finish(in)
	want := "+- KEYS -+--+\n| a~ > $ _ |\n+++\n+----+--+++++\nrows 1-5 a^b^"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	for _, r := range out {
		if r > 127 {
			t.Errorf("non-ASCII rune %q left", r)
		}
	}
}

func TestNFR5_TextWidensOnlyInAscii(t *testing.T) {
	a := theme.Theme{ASCII: true}
	if got := a.Text("PING   ✓ 1 item"); got != "PING   ok 1 item" {
		t.Errorf("got %q", got)
	}
	if got := a.Text("GET   ✗ refused: no… → x"); got != "GET   ERR refused: no~ -> x" {
		t.Errorf("got %q", got)
	}
	if got := (theme.Theme{}).Text("✓ …"); got != "✓ …" {
		t.Errorf("default theme changed text: %q", got)
	}
}

func TestAC20_SelectionIsReverseVideoWithoutColour(t *testing.T) {
	st := theme.Theme{NoColor: true}.Styles()
	for name, s := range map[string]lipgloss.Style{"sel": st.Sel, "dim": st.DimSel} {
		out := s.Render("row")
		if hasColour(out) {
			t.Errorf("%s: colour in %q", name, out)
		}
		if out == "row" {
			t.Errorf("%s: selection is invisible without colour", name)
		}
	}
	if st.Sel.Render("x") == st.DimSel.Render("x") {
		t.Error("focused and unfocused selections look the same")
	}
	if !strings.Contains(st.Sel.Render("x"), "7") {
		t.Errorf("focused selection is not reverse video: %q", st.Sel.Render("x"))
	}
}
