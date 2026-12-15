package textarea_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/textarea"
)

func typeAll(a textarea.Area, keys ...string) textarea.Area {
	for _, k := range keys {
		a = a.Key(k, "")
	}
	return a
}

func TestEnterMakesANewLineAndBackspaceJoinsThem(t *testing.T) {
	a := textarea.New("ab", 20, 5).Insert("cd")
	a = a.Key("enter", "").Insert("ef")
	if got := a.Text(); got != "abcd\nef" {
		t.Fatalf("text = %q", got)
	}
	a = typeAll(a, "backspace", "backspace", "backspace", "backspace")
	if got := a.Text(); got != "abc" {
		t.Errorf("after joining: %q", got)
	}
}

func TestArrowsHomeEndMoveTheCursor(t *testing.T) {
	a := textarea.New("one\ntwo", 20, 5) // cursor at the end of the text
	a = typeAll(a, "up", "home").Insert(">")
	if got := a.Text(); got != ">one\ntwo" {
		t.Errorf("text = %q", got)
	}
	a = typeAll(a, "end", "right").Insert("<") // right at line end goes to the next line's start
	if got := a.Text(); got != ">one\n<two" {
		t.Errorf("text = %q", got)
	}
	a = typeAll(a, "left", "left").Insert("!") // left at line start goes to the previous line's end
	if got := a.Text(); got != ">one!\n<two" {
		t.Errorf("text = %q", got)
	}
}

func TestPasteIsVerbatim(t *testing.T) {
	a := textarea.New("", 20, 5).Insert("a\r\nb\t c \n\nd")
	if got := a.Text(); got != "a\r\nb\t c \n\nd" {
		t.Errorf("text = %q", got)
	}
}

func TestTextIsExactlyTheInput(t *testing.T) {
	in := "x  \r\n\ttab é日本 \n"
	if got := textarea.New(in, 10, 3).Text(); got != in {
		t.Errorf("round trip = %q", got)
	}
	if got := textarea.New("", 10, 3).Text(); got != "" {
		t.Errorf("empty = %q", got)
	}
}

func TestDeleteRemovesTheRuneAfterTheCursorAndJoinsAtLineEnd(t *testing.T) {
	a := textarea.New("ab\ncd", 20, 5)
	a = typeAll(a, "up", "home", "delete")
	if a.Text() != "b\ncd" {
		t.Fatalf("text = %q", a.Text())
	}
	a = typeAll(a, "end", "delete")
	if a.Text() != "bcd" {
		t.Errorf("text = %q", a.Text())
	}
}

func TestLongTextScrollsAndTheCursorStaysInView(t *testing.T) {
	a := textarea.New(strings.Repeat("line\n", 30)+"last", 20, 4)
	v := a.View()
	if len(v) != 4 {
		t.Fatalf("view has %d rows", len(v))
	}
	if !strings.Contains(strings.Join(v, "\n"), "last") {
		t.Errorf("the cursor row is not in view:\n%s", strings.Join(v, "\n"))
	}
	a = typeAll(a, "ctrl+home")
	if !strings.HasPrefix(ansi.Strip(a.View()[0]), "line") {
		t.Errorf("top not shown: %q", a.View()[0])
	}
	a = typeAll(a, "pgdown")
	if a.Row() != 3 { // a page is one row less than the height
		t.Errorf("pgdown moved to row %d", a.Row())
	}
}

func TestLongLinesWrapAndUpDownWalkTheWrappedRows(t *testing.T) {
	a := textarea.New("0123456789abcdefghij", 8, 6) // 7 cells of text per row
	v := a.View()
	if !strings.HasPrefix(v[0], "0123456 ") || !strings.HasPrefix(v[1], "789abcd ") {
		t.Errorf("view = %q", v)
	}
	a = typeAll(a, "up").Insert("|") // from the third row to the second
	if got := a.Text(); !strings.Contains(got, "|") || strings.Index(got, "|") < 7 || strings.Index(got, "|") > 14 {
		t.Errorf("text = %q", got)
	}
}

func TestControlCharactersAreDrawnAsSymbolsAndNeverRaw(t *testing.T) {
	a := textarea.New("a\tb\rc", 20, 3)
	row := a.View()[0]
	if strings.ContainsAny(row, "\t\r") {
		t.Errorf("raw control character in %q", row)
	}
	if a.Text() != "a\tb\rc" {
		t.Errorf("drawing changed the text: %q", a.Text())
	}
}

func TestTabKeyInsertsATab(t *testing.T) {
	a := textarea.New("", 10, 3).Key("tab", "")
	if a.Text() != "\t" {
		t.Errorf("text = %q", a.Text())
	}
}

func TestTypedRunesAreInserted(t *testing.T) {
	a := textarea.New("", 10, 3).Key("é", "é").Key("space", " ")
	if a.Text() != "é " {
		t.Errorf("text = %q", a.Text())
	}
}

// A rune that EscapeName escapes everywhere else is escaped here too: a C1
// control (U+009B is CSI on some terminals) or a bidi override must not reach
// the terminal as itself. The text is untouched.
func TestEDIT9_RunesThatEveryOtherScreenEscapesAreEscapedHere(t *testing.T) {
	in := "a\u009bb\u202ec\u2028d\ufeffe\x1bf"
	a := textarea.New(in, 40, 3)
	row := ansi.Strip(a.View()[0])
	for _, raw := range []string{"\u009b", "\u202e", "\u2028", "\ufeff", "\x1b"} {
		if strings.Contains(row, raw) {
			t.Errorf("raw %U in %q", []rune(raw)[0], row)
		}
	}
	for _, want := range []string{`\u009b`, `\u202e`, `\u2028`, `\ufeff`, "␛"} {
		if !strings.Contains(row, want) {
			t.Errorf("%q is not shown as %s", row, want)
		}
	}
	if a.Text() != in {
		t.Errorf("drawing changed the text: %q", a.Text())
	}
	if w := ansi.StringWidth(a.View()[0]); w != 40 {
		t.Errorf("row is %d cells, want 40: width is measured on the shown form", w)
	}
}

// `up` from the end of a wrapped line used to stay where it was: the column
// capped at the end of the row above is the start of the row below.
func TestEDIT9_UpOnAWrappedLineMovesToTheRowAbove(t *testing.T) {
	a := textarea.New("0123456789abcdefghijk", 8, 6) // rows of 7: [0,7) [7,14) [14,21)
	a = a.Key("up", "").Insert("|")
	if got := a.Text(); got != "0123456789abc|defghijk" { // the last cell of the row above, not the first of this one
		t.Errorf("after up: %q", got)
	}
	a = textarea.New("0123456789abcdefghijk", 8, 6).Key("up", "").Key("up", "").Insert("|")
	if got := a.Text(); got != "012345|6789abcdefghijk" {
		t.Errorf("after up up: %q", got)
	}
	a = textarea.New("0123456789abcdefghijk", 8, 6).Key("ctrl+home", "").Key("down", "").Key("down", "").Insert("|")
	if got := a.Text(); got != "0123456789abcd|efghijk" {
		t.Errorf("after down down: %q", got)
	}
}

// Width and movement are by grapheme cluster: a family emoji is one cell of
// 2 columns, one step of the cursor and, I chose, one backspace.
func TestEDIT9_AGraphemeClusterIsOneStepAndTwoCells(t *testing.T) {
	family := "\U0001F468\u200d\U0001F469\u200d\U0001F467" // man, woman, girl joined by ZWJ
	a := textarea.New("a"+family+"b", 6, 3) // 5 cells of text per row: all on one row
	if rows := a.View(); !strings.Contains(ansi.Strip(rows[0]), "a"+family+"b") || len(rows) != 3 {
		t.Errorf("view = %q", rows)
	}
	if w := ansi.StringWidth(a.View()[0]); w != 6 {
		t.Errorf("row is %d cells", w)
	}
	a = a.Key("left", "").Key("left", "").Insert("|") // over b, then over the whole emoji
	if got := a.Text(); got != "a|"+family+"b" {
		t.Errorf("left left: %q", got)
	}
	a = textarea.New("a"+family+"b", 20, 3).Key("left", "").Key("backspace", "")
	if got := a.Text(); got != "ab" {
		t.Errorf("backspace over the emoji: %q", got)
	}
	a = textarea.New("a"+family+"b", 20, 3).Key("home", "").Key("right", "").Key("delete", "")
	if got := a.Text(); got != "ab" {
		t.Errorf("delete before the emoji: %q", got)
	}
	// Wrapping never cuts a cluster: a 3-cell row holds "a" and then the emoji does not fit with it.
	b := textarea.New("a"+family+family, 4, 6) // 3 cells per row
	for _, r := range b.View() {
		if s := ansi.Strip(r); strings.ContainsRune(s, 0x200d) && !strings.Contains(s, family) {
			t.Errorf("a cluster was cut: %q", s)
		}
	}
}
