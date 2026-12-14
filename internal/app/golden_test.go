package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/theme"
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
			f.Script("SCAN", executor.Reply{Value: []any{"0", []any{}}}, 1200*time.Microsecond)
			m := start(t, f)
			m, _ = run(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			testkit.Golden(t, fmt.Sprintf("testdata/skeleton_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}

// Golden screen of a failed refresh below 24 rows. Ticket 24 replaced the
// one-line full header there with minimal mode: stale and the warning flash
// share the minimal header's one line, flush right (HEAD-3, MIN-6).
func TestGolden_MinimalStaleHeaderWithFlash(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	f := headerFake(t)
	m, c := startClock(t, f)
	f.Script("INFO", executor.Reply{Err: errors.New("LOADING dataset")}, time.Millisecond)
	m = c.fire(t, m, 5*time.Second)
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 100, Height: 12})
	testkit.Golden(t, "testdata/minimal_stale_100x12.golden", screen(m)+"\n")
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

// Golden screens of the keys list: mixed types, TTLs, a binary name, an
// unsupported type, the second key selected.
func TestGolden_KeysList(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	d := &db{
		Names: []string{"session:1042", "user:1042", "queue:jobs", "bin\xff\x00key", "stats:json", "a-key-name-that-is-much-too-long-to-fit-in-the-first-column-of-an-80-column-terminal"},
		Types: map[string]string{"user:1042": "hash", "queue:jobs": "list", "stats:json": "ReJSON-RL"},
		TTLs:  map[string]int64{"session:1042": 7200, "user:1042": 45},
	}
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _ := startKeys(t, d)
			m, _ = run(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m = press(t, m, "j")
			testkit.Golden(t, fmt.Sprintf("testdata/keys_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
}

// Golden 80x24 screen with the `:` prompt open on the hint bar's line, the
// command bar still under it (RAW-1).
func TestGolden_CommandPrompt80x24(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m, _ := startKeys(t, &db{Names: []string{"session:1042", "user:1042"}})
	m = press(t, m, ":", "d", "b", " ", "2")
	testkit.Golden(t, "testdata/prompt_80x24.golden", screen(m)+"\n")
}

// Golden screens of ticket 15: the confirm dialog over the keys list (EDIT-1,
// mockup d), the RENAME overwrite dialog (EDIT-7) and the `t` prompt on the
// hint bar's line (EDIT-6).
func TestGolden_KeyActions(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			steps := map[string][]string{
				"confirm":   {"d"},
				"overwrite": {"r", "s", "e", "s", "s", "i", "o", "n", ":", "9", "enter", "y"},
				"ttl":       {"t", "9", "0"},
			}
			for name, keys := range steps {
				m, _ := startKeys(t, writeDB())
				m = resizeTo(t, m, size[0], size[1])
				m = press(t, m, keys...)
				testkit.Golden(t, fmt.Sprintf("testdata/%s_%dx%d.golden", name, size[0], size[1]), screen(m)+"\n")
			}
		})
	}
}

// Golden minimal screens (ticket 24, AC-23, mockup i): 60x12 automatic
// minimal on a replica in read-only mode with the capped-list warning, a
// value pane at 80x24, and the ASCII form at 60x12.
func TestGolden_Minimal(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Run("60x12 replica RO capped", func(t *testing.T) {
		names := []string{"session:abc123", "user:1"}
		for i := 2; i < 10600; i++ {
			names = append(names, fmt.Sprintf("key:%05d", i))
		}
		d := &db{Names: names, Types: map[string]string{"user:1": "hash"}, TTLs: map[string]int64{"session:abc123": 7200}}
		m, _, _ := startModeClock(t, d, app.Options{ReadOnly: true}, replicaInfoReply)
		m = resizeMode(t, m, 60, 12)
		for i := 0; i < 60; i++ {
			m = press(t, m, "m")
		}
		if !strings.Contains(line0(m), "list capped") {
			t.Fatalf("the capped warning must flash:\n%s", screen(m))
		}
		testkit.Golden(t, "testdata/minimal_60x12.golden", screen(m)+"\n")
	})
	t.Run("80x24 value pane", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "j", "j", "enter", "z")
		testkit.Golden(t, "testdata/minimal_value_80x24.golden", screen(m)+"\n")
	})
	t.Run("60x12 ascii", func(t *testing.T) {
		th := theme.Theme{NoColor: true, ASCII: true}
		m, _, _ := startModeClock(t, minimalDB(), app.Options{ReadOnly: true, Theme: th}, replicaInfoReply)
		m = resizeMode(t, m, 60, 12)
		mm, _ := m.(app.Model).Show(flash.Message{Level: flash.Warn, Text: "list capped"})
		testkit.Golden(t, "testdata/minimal_ascii_60x12.golden", screen(mm)+"\n")
	})
}
