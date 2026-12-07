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
