package value_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/value"
)

func TestVIEW10_DetectPicksTheFormatTheValueOpensIn(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want value.Format
	}{
		{"object", `{"a":1}`, value.JSON},
		{"array with spaces", " \n[1, 2]\n", value.JSON},
		{"plain text", "hello world\nsecond line", value.Text},
		{"empty", "", value.Text},
		{"multibyte utf-8", "héllo → wörld ✓", value.Text},
		{"a bare number is text, not json", "42", value.Text},
		{"a bare word is text", "true", value.Text},
		{"broken json", `{"a":`, value.Text},
		{"non-utf-8", "\xff\xfe\x00abc", value.Hex},
		{"lone continuation byte", "ab\x80cd", value.Hex},
		{"nul in valid utf-8", "ab\x00cd", value.Hex},
		{"control bytes", "\x01\x02\x03", value.Hex},
		{"tabs and newlines are text", "a\tb\r\nc", value.Text},
		{"json with a non-utf-8 string is hex", "{\"a\":\"\xff\"}", value.Hex},
	} {
		if got := value.Detect([]byte(tc.in)); got != tc.want {
			t.Errorf("%s: Detect(%q) = %v, want %v", tc.name, tc.in, got, tc.want)
		}
	}
}

// A window cut out of a larger value starts and ends anywhere, also inside a
// multibyte rune: that must not turn a UTF-8 value into hex.
func TestVIEW10_ACuttedRuneAtAWindowEdgeDoesNotFlipToHex(t *testing.T) {
	whole := []byte("aé→✓b") // é is 2 bytes, → and ✓ are 3
	for cut := 1; cut < len(whole); cut++ {
		if got := value.DetectWindow(whole[:cut]); got != value.Text {
			t.Errorf("window ending at byte %d: %v, want text", cut, got)
		}
		if got := value.DetectWindow(whole[cut:]); got != value.Text {
			t.Errorf("window starting at byte %d: %v, want text", cut, got)
		}
	}
	// A whole value is not forgiven: the same bytes are invalid on their own.
	if got := value.Detect(whole[:2]); got != value.Hex {
		t.Errorf("whole value ending mid-rune = %v, want hex", got)
	}
	// Binary stays binary in the middle of a window.
	if got := value.DetectWindow([]byte("ab\xffcd")); got != value.Hex {
		t.Errorf("window with a bad byte inside = %v, want hex", got)
	}
}

func TestVIEW10_FCyclesTextJSONHex(t *testing.T) {
	f := value.Text
	var got []value.Format
	for range 4 {
		f = f.Next()
		got = append(got, f)
	}
	want := []value.Format{value.JSON, value.Hex, value.Text, value.JSON}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cycle = %v, want %v", got, want)
		}
	}
	for f, name := range map[value.Format]string{value.Text: "text", value.JSON: "json", value.Hex: "hex"} {
		if f.String() != name {
			t.Errorf("%d.String() = %q, want %q", f, f.String(), name)
		}
	}
}

func TestVIEW10_JSONIsPrettyPrintedWithTwoSpaces(t *testing.T) {
	lines, note := value.Render([]byte(`{"user_id":1042,"roles":["admin","billing"],"n":{"x":1.50}}`), value.JSON, 0)
	if note != value.NoteNone {
		t.Fatalf("valid JSON came with the note %v", note)
	}
	want := []string{
		`{`,
		`  "user_id": 1042,`,
		`  "roles": [`,
		`    "admin",`,
		`    "billing"`,
		`  ],`,
		`  "n": {`,
		`    "x": 1.50`, // the number is kept as written, never re-encoded
		`  }`,
		`}`,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestVIEW10_JSONFormatOnNonJSONShowsTheTextAndSaysSo(t *testing.T) {
	lines, note := value.Render([]byte("not json\nat all"), value.JSON, 0)
	if note != value.NoteNotJSON {
		t.Errorf("note = %v for invalid JSON", note)
	}
	if strings.Join(lines, "|") != "not json|at all" {
		t.Errorf("lines = %q, want the text", lines)
	}
}

func TestVIEW10_HexShowsOffsetBytesAndASCIIPerSixteenBytes(t *testing.T) {
	in := []byte("Hello, world!\n\x00\xffABCD")
	lines, _ := value.Render(in, value.Hex, 0)
	want := []string{
		"000000  48 65 6c 6c 6f 2c 20 77 6f 72 6c 64 21 0a 00 ff  Hello, world!...",
		"000010  41 42 43 44                                      ABCD",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("hex:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestVIEW10_HexOffsetsStartAtTheWindowsPlaceInTheValue(t *testing.T) {
	lines, _ := value.Render([]byte("AB"), value.Hex, 65536)
	if want := "010000  41 42"; !strings.HasPrefix(lines[0], want) {
		t.Errorf("row = %q, want it to start %q", lines[0], want)
	}
	lines, _ = value.Render([]byte("AB"), value.Hex, 100<<20)
	if want := "06400000  41 42"; !strings.HasPrefix(lines[0], want) {
		t.Errorf("row = %q, want it to start %q (wider offset past 16 MB)", lines[0], want)
	}
}

func TestVIEW10_TextSplitsLinesExpandsTabsAndEscapesWhatWouldBreakTheScreen(t *testing.T) {
	lines, _ := value.Render([]byte("a\tb\r\nc\x1b[31m\nlast\n"), value.Text, 0)
	want := []string{"a    b", `c\x1b[31m`, "last", ""}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("lines = %q, want %q", lines, want)
	}
	// A rune cut at a window edge is shown as its bytes, not as garbage.
	lines, _ = value.Render([]byte("ab\xc3"), value.Text, 0)
	if lines[0] != `ab\xc3` {
		t.Errorf("cut rune: %q", lines[0])
	}
}

func TestVIEW11_RenderNeverChangesTheBytes(t *testing.T) {
	in := []byte("{\"a\" :  [1,2]}\n\xff")
	keep := bytes.Clone(in)
	for _, f := range []value.Format{value.Text, value.JSON, value.Hex} {
		value.Render(in, f, 0)
		value.DetectWindow(in)
	}
	if !bytes.Equal(in, keep) {
		t.Errorf("input changed: %q", in)
	}
}

// A tiny value that indents to a huge one must not be pretty-printed: 9000
// brackets are valid JSON and would indent to ~162 MB.
func TestVIEW10_ADeeplyNestedBombIsNotPrettyPrinted(t *testing.T) {
	bombs := map[string]string{
		"deep":          strings.Repeat("[", 9000) + strings.Repeat("]", 9000),
		"wide and deep": "[" + strings.Repeat(strings.Repeat("[", 60)+strings.Repeat("]", 60)+",", 99) + strings.Repeat("[", 60) + strings.Repeat("]", 60) + "]", // 61 deep, 100 times
	}
	for name, bomb := range bombs {
		if got := value.Detect([]byte(bomb)); got == value.JSON {
			t.Errorf("%s: Detect picked JSON for a value that cannot be pretty-printed", name)
		}
		lines, note := value.Render([]byte(bomb), value.JSON, 0)
		if note != value.NoteTooBig {
			t.Errorf("%s: note = %v", name, note)
		}
		total := 0
		for _, l := range lines {
			total += len(l) + 1
		}
		if total > 1<<20 || total > 4*len(bomb)+4096 {
			t.Errorf("%s: rendered %d bytes from %d", name, total, len(bomb))
		}
	}
}

func TestVIEW10_ModestNestingStillPrettyPrints(t *testing.T) {
	in := strings.Repeat("[", 40) + "1" + strings.Repeat("]", 40)
	if value.Detect([]byte(in)) != value.JSON {
		t.Error("40 levels is ordinary JSON")
	}
	if _, note := value.Render([]byte(in), value.JSON, 0); note != value.NoteNone {
		t.Errorf("note = %v", note)
	}
	if lines, _ := value.Render([]byte("[[],{}]"), value.JSON, 0); strings.Join(lines, "|") != "[|  [],|  {}|]" {
		t.Errorf("empty containers: %q", lines)
	}
}

func BenchmarkRenderHexWindow(b *testing.B) {
	in := bytes.Repeat([]byte("0123456789abcdef"), value.PageSize/16)
	for b.Loop() {
		value.Render(in, value.Hex, 0)
	}
}

// Go's json.Valid rejects a UTF-8 BOM, so JSON that starts with one is text,
// and the BOM is shown escaped, not hidden. Pinned so a change of parser shows.
func TestVIEW10_JSONWithAUTF8BOMOpensAsText(t *testing.T) {
	in := []byte("\xef\xbb\xbf{\"a\":1}")
	if got := value.Detect(in); got != value.Text {
		t.Errorf("Detect = %v, want text", got)
	}
	lines, note := value.Render(in, value.JSON, 0)
	if note != value.NoteNotJSON || lines[0] != `\ufeff{"a":1}` {
		t.Errorf("JSON view: %q, note %v", lines, note)
	}
}
