package app_test

import (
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
			f := executor.NewFake()
			f.Script("PING", executor.Reply{Value: "PONG"}, 1200*time.Microsecond)
			m := start(t, f)
			m, _ = run(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			testkit.Golden(t, fmt.Sprintf("testdata/skeleton_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}
