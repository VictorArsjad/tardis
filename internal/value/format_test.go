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
		if got := value.Detect([]byte(tc.in), false); got != tc.want {
			t.Errorf("%s: Detect(%q) = %v, want %v", tc.name, tc.in, got, tc.want)
		}
	}
}

// A window cut out of a larger value starts and ends anywhere, also inside a
// multibyte rune: that must not turn a UTF-8 value into hex.
func TestVIEW10_ACuttedRuneAtAWindowEdgeDoesNotFlipToHex(t *testing.T) {
	whole := []byte("aé→✓b") // é is 2 bytes, → and ✓ are 3
	for cut := 1; cut < len(whole); cut++ {
		if got := value.Detect(whole[:cut], true); got != value.Text {
			t.Errorf("window ending at byte %d: %v, want text", cut, got)
		}
		if got := value.Detect(whole[cut:], true); got != value.Text {
			t.Errorf("window starting at byte %d: %v, want text", cut, got)
		}
	}
	// A whole value is not forgiven: the same bytes are invalid on their own.
	if got := value.Detect(whole[:2], false); got != value.Hex {
		t.Errorf("whole value ending mid-rune = %v, want hex", got)
	}
	// Binary stays binary in the middle of a window.
	if got := value.Detect([]byte("ab\xffcd"), true); got != value.Hex {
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
	lines, ok := value.Render([]byte(`{"user_id":1042,"roles":["admin","billing"],"n":{"x":1.50}}`), value.JSON, 0)
	if !ok {
		t.Fatal("valid JSON reported as not valid")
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
	lines, ok := value.Render([]byte("not json\nat all"), value.JSON, 0)
	if ok {
		t.Error("ok = true for invalid JSON")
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
		value.Detect(in, true)
	}
	if !bytes.Equal(in, keep) {
		t.Errorf("input changed: %q", in)
	}
}
