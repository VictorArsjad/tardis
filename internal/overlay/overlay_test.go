package overlay_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/overlay"
)

func bg(w, h int) string {
	rows := make([]string, h)
	for i := range rows {
		rows[i] = strings.Repeat(fmt.Sprintf("%d", i%10), w)
	}
	return strings.Join(rows, "\n")
}

func box(n int) overlay.Box {
	var lines []string
	for i := 0; i < n; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	return overlay.New("Title", "j/k scroll   Esc close", lines, "esc", "?")
}

func TestHELP1_BoxIsCenteredAndTheViewShowsAround(t *testing.T) {
	b := box(3).Fit(overlay.Rect{W: 40, H: 12}, overlay.Rect{Y: 1, W: 40, H: 8})
	out := strings.Split(b.Render(bg(40, 12), false), "\n")
	if len(out) != 12 {
		t.Fatalf("%d lines", len(out))
	}
	for i, l := range out {
		if w := ansi.StringWidth(l); w != 40 {
			t.Errorf("line %d is %d cells: %q", i, w, l)
		}
	}
	if !strings.Contains(strings.Join(out, "\n"), "Title") || !strings.Contains(strings.Join(out, "\n"), "line 02") {
		t.Errorf("box missing:\n%s", strings.Join(out, "\n"))
	}
	if out[0] != strings.Repeat("0", 40) {
		t.Errorf("a line outside the box changed: %q", out[0])
	}
	// The row of the box shows the view on both sides of it.
	for _, l := range out {
		if strings.Contains(l, "line 01") && (l[0] < '0' || l[0] > '9' || l[0] != l[len(l)-1]) {
			t.Errorf("view not visible around the box: %q", l)
		}
	}
}

func TestHELP1_ScrollMovesAndStopsAtTheEnds(t *testing.T) {
	b := box(30).Fit(overlay.Rect{W: 60, H: 14}, overlay.Rect{W: 60, H: 14})
	show := func(b overlay.Box) string { return ansi.Strip(b.Render(bg(60, 14), false)) }
	if !strings.Contains(show(b), "line 00") || strings.Contains(show(b), "line 29") {
		t.Fatalf("start:\n%s", show(b))
	}
	b = b.Scroll(-1) // not before the first line
	if !strings.Contains(show(b), "line 00") {
		t.Errorf("scrolled above the top")
	}
	for i := 0; i < 100; i++ {
		b = b.Scroll(1)
	}
	if !strings.Contains(show(b), "line 29") || strings.Contains(show(b), "line 00") {
		t.Errorf("end:\n%s", show(b))
	}
}

func TestHELP1_TooSmallATerminalFillsTheScreen(t *testing.T) {
	b := box(20).Fit(overlay.Rect{W: 20, H: 8}, overlay.Rect{Y: 1, W: 20, H: 4})
	if !b.Full() {
		t.Fatal("want the box to fill the screen")
	}
	out := strings.Split(b.Render(bg(20, 8), false), "\n")
	if len(out) != 8 || !strings.HasPrefix(out[0], "┌") || !strings.HasPrefix(out[7], "└") {
		t.Errorf("not full screen:\n%s", strings.Join(out, "\n"))
	}
	big := box(3).Fit(overlay.Rect{W: 80, H: 24}, overlay.Rect{Y: 3, W: 80, H: 19})
	if big.Full() {
		t.Error("a roomy terminal must not fill the screen")
	}
}

func TestHELP1_DimOnlyWhenAsked(t *testing.T) {
	b := box(2).Fit(overlay.Rect{W: 40, H: 10}, overlay.Rect{W: 40, H: 10})
	styled := "\x1b[1mhello\x1b[m" + strings.Repeat(" ", 35)
	rows := strings.Repeat(styled+"\n", 9) + styled
	if out := b.Render(rows, false); !strings.Contains(strings.Split(out, "\n")[0], "\x1b[1m") {
		t.Error("undimmed background lost its styling")
	}
	out := b.Render(rows, true)
	first := strings.Split(out, "\n")[0]
	if !strings.Contains(first, "\x1b[2m") || strings.Contains(first, "\x1b[1m") {
		t.Errorf("dimmed line = %q", first)
	}
}

func TestHELP1_CloseKeys(t *testing.T) {
	b := box(1)
	for _, k := range []string{"esc", "?"} {
		if !b.Closes(k) {
			t.Errorf("%q should close", k)
		}
	}
	if b.Closes("x") {
		t.Error("x closes")
	}
}

func TestHELP1_WithLinesKeepsTheScroll(t *testing.T) {
	area := overlay.Rect{W: 60, H: 14}
	b := box(30).Fit(area, area).Scroll(5)
	var lines []string
	for i := 0; i < 30; i++ {
		lines = append(lines, fmt.Sprintf("new %02d", i))
	}
	b = b.WithLines(lines).Fit(area, area)
	out := ansi.Strip(b.Render(bg(60, 14), false))
	if !strings.Contains(out, "new 05") || strings.Contains(out, "new 04") || strings.Contains(out, "line ") {
		t.Errorf("scroll lost or old lines kept:\n%s", out)
	}
	short := b.WithLines(lines[:3]).Fit(area, area)
	if out := ansi.Strip(short.Render(bg(60, 14), false)); !strings.Contains(out, "new 00") {
		t.Errorf("scroll must be clamped to the new content:\n%s", out)
	}
}

func TestHELP1_RenderBeforeFitIsSafeAndCentersOnTheScreen(t *testing.T) {
	out := box(3).Render(bg(40, 12), false)
	lines := strings.Split(out, "\n")
	if len(lines) != 12 || !strings.Contains(out, "line 02") || !strings.Contains(out, "Title") {
		t.Errorf("unfitted render:\n%s", out)
	}
	for i, l := range lines {
		if ansi.StringWidth(l) != 40 {
			t.Errorf("line %d is %d cells", i, ansi.StringWidth(l))
		}
	}
}

// The command log pins its column header: it stays while the rows scroll, and
// Reveal brings a row into view with the least scrolling.
func TestCMD2_PinnedHeadStaysAndRevealScrollsToTheRow(t *testing.T) {
	b := box(30).WithHead("HEAD").Fit(overlay.Rect{W: 60, H: 14}, overlay.Rect{W: 60, H: 14})
	show := func(b overlay.Box) string { return ansi.Strip(b.Render(bg(60, 14), false)) }
	if s := show(b); !strings.Contains(s, "HEAD") || !strings.Contains(s, "line 00") || strings.Contains(s, "line 10") {
		t.Fatalf("start:\n%s", s)
	}
	b = b.Reveal(29)
	if s := show(b); !strings.Contains(s, "HEAD") || !strings.Contains(s, "line 29") || strings.Contains(s, "line 00") {
		t.Errorf("reveal last:\n%s", s)
	}
	b = b.Reveal(29 - 3) // already visible: no scrolling
	if s := show(b); !strings.Contains(s, "line 29") {
		t.Errorf("a visible row must not scroll:\n%s", s)
	}
	b = b.Reveal(0)
	if s := show(b); !strings.Contains(s, "HEAD") || !strings.Contains(s, "line 00") || strings.Contains(s, "line 29") {
		t.Errorf("reveal first:\n%s", s)
	}
}

func TestCMD3_RetitleChangesTitleAndFooterNotTheScroll(t *testing.T) {
	b := box(30).Fit(overlay.Rect{W: 60, H: 14}, overlay.Rect{W: 60, H: 14}).Scroll(5)
	s := ansi.Strip(b.Retitle("Other", "foot").Render(bg(60, 14), false))
	if !strings.Contains(s, "Other") || !strings.Contains(s, "foot") || strings.Contains(s, "Title") || !strings.Contains(s, "line 05") {
		t.Errorf("\n%s", s)
	}
}

// Virtual rows: the owner gives a count and a row function, and only the rows
// on show are ever asked for (the command log has up to 5,000).
func TestCMD4_VirtualRowsAreBuiltOnlyWhenVisible(t *testing.T) {
	asked := map[int]bool{}
	row := func(i int) string { asked[i] = true; return fmt.Sprintf("row %04d", i) }
	b := overlay.New("Title", "foot", nil).WithHead("HEAD"+strings.Repeat(" ", 20)).WithRows(5000, row).
		Fit(overlay.Rect{W: 60, H: 14}, overlay.Rect{W: 60, H: 14})
	out := ansi.Strip(b.Render(bg(60, 14), false))
	if !strings.Contains(out, "row 0000") || strings.Contains(out, "row 0020") {
		t.Fatalf("start:\n%s", out)
	}
	if len(asked) > 14 {
		t.Errorf("%d rows built for a 14-line screen", len(asked))
	}
	b = b.Reveal(4999)
	if out := ansi.Strip(b.Render(bg(60, 14), false)); !strings.Contains(out, "row 4999") || strings.Contains(out, "row 0000") {
		t.Errorf("end:\n%s", out)
	}
	if len(asked) > 40 {
		t.Errorf("%d rows built in all", len(asked))
	}
}

// Keep remembers a row that must be in view: it is applied at every Fit, so a
// rebuilt box (new content, new size) lands on it without a second step.
func TestCMD2_KeepScrollsToTheRowAtFit(t *testing.T) {
	b := box(30).Keep(25).Fit(overlay.Rect{W: 60, H: 14}, overlay.Rect{W: 60, H: 14})
	if out := ansi.Strip(b.Render(bg(60, 14), false)); !strings.Contains(out, "line 25") || strings.Contains(out, "line 00") {
		t.Errorf("\n%s", out)
	}
	next := box(30).Keep(26).ScrollLike(b).Fit(overlay.Rect{W: 60, H: 14}, overlay.Rect{W: 60, H: 14})
	if out := ansi.Strip(next.Render(bg(60, 14), false)); !strings.Contains(out, "line 26") || !strings.Contains(out, "line 20") {
		t.Errorf("a kept row already near the view moves it no further than needed:\n%s", out)
	}
}

func TestRAW1_ScrollToAndPageMoveByRowsAndStayInside(t *testing.T) {
	b := box(30).Fit(overlay.Rect{W: 60, H: 14}, overlay.Rect{W: 60, H: 14}) // 9 rows on show
	show := func(b overlay.Box) string { return ansi.Strip(b.Render(bg(60, 14), false)) }
	b = b.ScrollTo(12)
	if out := show(b); !strings.Contains(out, "line 12") || strings.Contains(out, "line 11") {
		t.Errorf("ScrollTo(12):\n%s", out)
	}
	if out := show(b.ScrollTo(1000)); !strings.Contains(out, "line 29") || strings.Contains(out, "line 20") {
		t.Errorf("ScrollTo past the end stays at the end:\n%s", out)
	}
	if out := show(b.ScrollTo(0).Page(1)); !strings.Contains(out, "line 09") || strings.Contains(out, "line 08") {
		t.Errorf("Page(1):\n%s", out)
	}
	if out := show(b.Page(-1).Page(-1).Page(-1)); !strings.Contains(out, "line 00") {
		t.Errorf("Page(-1) stops at the top:\n%s", out)
	}
}
