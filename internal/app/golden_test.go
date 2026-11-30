package app_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// Golden screens of the walking skeleton (ADR-0004), colour off.
func TestGolden_WalkingSkeleton(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := executor.NewFake(t)
			f.Script("PING", executor.Reply{Value: "PONG"}, 1200*time.Microsecond)
			f.Script("INFO", executor.Reply{Value: infoReply}, time.Millisecond)
			f.Script("DBSIZE", executor.Reply{Value: int64(1204)}, time.Millisecond)
			m := start(t, f)
			m, _ = run(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			testkit.Golden(t, fmt.Sprintf("testdata/skeleton_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}

// Golden screen of a failed refresh below 24 rows: old values and (stale) in the
// one-line header, the warning flash in the top border (HEAD-3, HELP-5).
func TestGolden_StaleHeaderWithFlash(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	f := headerFake(t)
	m, c := startClock(t, f)
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING dataset")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 100, Height: 12})
	testkit.Golden(t, "testdata/header_stale_100x12.golden", screen(m)+"\n")
}

// Golden 80x24 screen with (stale) in the 3-line header and the flash in the
// top border.
func TestGolden_HeaderFlashAndStale80x24(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	f := headerFake(t)
	m, c := startClock(t, f)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING Redis is loading the dataset in memory")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	testkit.Golden(t, "testdata/header_flash_stale_80x24.golden", screen(m)+"\n")
}
