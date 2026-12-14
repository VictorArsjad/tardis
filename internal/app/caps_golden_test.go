package app_test

import (
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

var capSizes = [][2]int{{80, 24}, {120, 40}}

// Golden screens of a user without INFO and DBSIZE: the header fields show -,
// the flash says so once (CAP-1..3).
func TestGolden_CapsHeaderDashes(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range capSizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _, _ := startDenied(t, writeDB(), "INFO", nopermInfo, "DBSIZE", "ERR unknown command 'DBSIZE'")
			m = resizeTo(t, m, size[0], size[1])
			testkit.Golden(t, fmt.Sprintf("testdata/caps_header_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}

// Golden screens of the help modal once UNLINK is refused: the row says
// `unavailable here` with the reason (CAP-4).
func TestGolden_CapsHelpUnavailableRow(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range capSizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, f, _ := startDenied(t, writeDB())
			denied(f, "UNLINK", nopermUnlink)
			m = resizeTo(t, m, size[0], size[1])
			m = press(t, m, "d", "y", "?")
			testkit.Golden(t, fmt.Sprintf("testdata/caps_help_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}

// Golden screens of the SCAN-refused error screen (CAP-5).
func TestGolden_CapsScanRefused(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range capSizes {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			f := executor.NewFake(t)
			scriptServer(f)
			f.Script("SCAN", executor.Reply{Err: fmt.Errorf("NOPERM this user has no permissions to run the 'scan' command")}, time.Millisecond)
			m := start(t, f)
			m, _ = run(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			testkit.Golden(t, fmt.Sprintf("testdata/caps_scan_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}
