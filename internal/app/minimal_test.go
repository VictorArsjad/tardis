package app_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// Ticket 24 (MIN-1..9, AC-23): minimal mode.

const replicaInfoReply = "# Server\r\nredis_version:7.4.1\r\nconnected_clients:3\r\n" +
	"# Memory\r\nused_memory_human:1.00M\r\n# Replication\r\nrole:slave\r\n"

func minimalDB() *db {
	return &db{
		Names:  []string{"session:abc123", "user:1", "user:1042", "queue"},
		Types:  map[string]string{"user:1": "hash", "user:1042": "hash", "queue": "list"},
		TTLs:   map[string]int64{"session:abc123": 7200, "user:1042": 45},
		Hashes: map[string][]testkit.Field{"user:1042": {{Name: "name", Value: "Ana"}, {Name: "plan", Value: "pro"}}},
		Values: map[string]string{"session:abc123": "hello"},
	}
}

// startModeClock is startKeysClock with session options and an INFO reply.
func startModeClock(t *testing.T, d *db, opts app.Options, info string) (tea.Model, *executor.Fake, *clock) {
	t.Helper()
	f := executor.NewFake(t)
	testkit.GuardValueReads(t, f)
	f.SetNow(func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) })
	installDB(f, d)
	if info != "" {
		f.Script("INFO", executor.Reply{Value: info}, 0)
	}
	c := &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	opts.Clock = c
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:6379"
	}
	var m tea.Model = app.New(f, opts)
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, f, c
}

func resizeMode(t *testing.T, m tea.Model, w, h int) tea.Model {
	t.Helper()
	m, _ = run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func screenLines(m tea.Model) []string { return strings.Split(screen(m), "\n") }

func line0(m tea.Model) string { return strings.TrimRight(screenLines(m)[0], " ") }

func lastLine(m tea.Model) string {
	ls := screenLines(m)
	return strings.TrimRight(ls[len(ls)-1], " ")
}

func traceOf(f *executor.Fake) []string {
	var out []string
	for _, r := range f.Records() {
		out = append(out, r.Display())
	}
	return out
}

// MIN-7, AC-23: below 24 rows tardis is minimal without any key press, and
// back at 24 rows it is full again (no explicit choice made).
func TestMIN7_AutoMinimalBelow24Rows(t *testing.T) {
	m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
	m = resizeMode(t, m, 60, 12)
	ls := screenLines(m)
	if len(ls) != 12 {
		t.Fatalf("want 12 lines, got %d:\n%s", len(ls), screen(m))
	}
	if got, want := line0(m), " 127.0.0.1:6379 db0"; got != want {
		t.Errorf("minimal header = %q, want %q", got, want)
	}
	for _, hidden := range []string{"╭", "│", "╰", "? help", "Redis 7.4.1", "master", "keys 1204"} {
		if strings.Contains(screen(m), hidden) {
			t.Errorf("minimal screen shows %q:\n%s", hidden, screen(m))
		}
	}
	if !strings.HasPrefix(ls[2], "▌session:abc123") {
		t.Errorf("selected row = %q, want the ▌ marker (mockup i):\n%s", ls[2], screen(m))
	}
	if row := rowWith(screen(m), "user:1"); !strings.Contains(row, "hash") || !strings.HasSuffix(strings.TrimSpace(row), "-") {
		t.Errorf("user:1 row = %q, want hash with short TTL -", row)
	}
	m = resizeMode(t, m, 80, 24)
	if !strings.HasPrefix(screenLines(m)[3], "╭") || !strings.Contains(line0(m), "Server:") {
		t.Errorf("back at 24 rows the full header and border must return:\n%s", screen(m))
	}
}

// MIN-7: an explicit z wins over the automatic height choice in both
// directions, across resizes.
func TestMIN7_ZTogglesAndExplicitWinsAcrossResize(t *testing.T) {
	m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
	m = press(t, m, "z")
	if strings.Contains(screen(m), "╭") {
		t.Fatalf("z at 24 rows must go minimal:\n%s", screen(m))
	}
	for _, size := range [][2]int{{60, 12}, {80, 24}, {120, 40}} {
		m = resizeMode(t, m, size[0], size[1])
		if strings.Contains(screen(m), "╭") {
			t.Errorf("explicit minimal lost at %dx%d:\n%s", size[0], size[1], screen(m))
		}
	}
	m = press(t, m, "z")
	if !strings.Contains(screen(m), "╭") {
		t.Fatalf("z again must go full:\n%s", screen(m))
	}
	m = resizeMode(t, m, 60, 12)
	if !strings.Contains(screen(m), "╭") || !strings.Contains(line0(m), "Server:") {
		t.Errorf("explicit full must win below 24 rows:\n%s", screen(m))
	}
	if n := len(screenLines(m)); n != 12 {
		t.Errorf("explicit full at 12 rows: %d lines", n)
	}
	m = press(t, m, "z")
	if strings.Contains(screen(m), "╭") {
		t.Errorf("z at 12 rows (explicit full) must go minimal:\n%s", screen(m))
	}
}

// MIN-7: z also works in the value pane, and the open key survives it.
func TestMIN7_ZInTheValuePane(t *testing.T) {
	m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
	m = press(t, m, "j", "j", "enter")
	if b := topBorder(m); !strings.Contains(b, "TTL 45 (45s)") {
		t.Fatalf("full value title = %q", b)
	}
	m = press(t, m, "z")
	ls := screenLines(m)
	if strings.Contains(screen(m), "╭") || !strings.Contains(ls[1], "user:1042") || !strings.Contains(ls[1], "TTL 45s") {
		t.Errorf("minimal value pane title line = %q:\n%s", ls[1], screen(m))
	}
	if !strings.Contains(screen(m), "Ana") {
		t.Errorf("the value must survive z:\n%s", screen(m))
	}
	m = press(t, m, "z")
	if b := topBorder(m); !strings.Contains(b, "TTL 45 (45s)") {
		t.Errorf("back to full, border title = %q", b)
	}
	// At split width z still goes single-pane (minimal is single-pane
	// always), and back to the split when z returns to full.
	m = resizeMode(t, m, 120, 40)
	if !strings.Contains(screen(m), "┬") {
		t.Fatalf("setup: want the split view:\n%s", screen(m))
	}
	m = press(t, m, "z")
	if strings.Contains(screen(m), "┬") || strings.Contains(screen(m), "╭") || !strings.Contains(screen(m), "Ana") {
		t.Errorf("minimal at 120 columns must be single-pane:\n%s", screen(m))
	}
	m = press(t, m, "z")
	if !strings.Contains(screen(m), "┬") || !strings.Contains(screen(m), "Ana") {
		t.Errorf("back to full at 120 columns must restore the split:\n%s", screen(m))
	}
}

// MIN-8: z sends no Redis command and keeps the filter, the scan state
// (cursor and loaded keys), the selection and the open key.
func TestMIN8_ZPreservesStateAndSendsNothing(t *testing.T) {
	t.Run("keys list: filter, loaded pages, selection", func(t *testing.T) {
		m, f, _ := startModeClock(t, &db{Names: numbered(450)}, app.Options{}, "")
		m = press(t, m, "/", "k", "e", "y", ":", "0", "enter") // filter key:0
		m = press(t, m, "m", "G")                              // second page, last loaded key selected
		if !strings.Contains(screen(m), "key:00399") {
			t.Fatalf("setup lost the second page:\n%s", screen(m))
		}
		before := traceOf(f)
		beforeScans := len(scans(f))
		m = press(t, m, "z")
		if got := traceOf(f); !slices.Equal(got, before) {
			t.Fatalf("z sent commands: %v -> %v", before, got)
		}
		if row := rowWith(screen(m), "key:00399"); !strings.HasPrefix(row, "▌key:00399") {
			t.Errorf("minimal selection row = %q, want key:00399 still selected", row)
		}
		m = press(t, m, "z")
		if got := traceOf(f); !slices.Equal(got, before) {
			t.Fatalf("z back sent commands: %v -> %v", before, got)
		}
		if b := topBorder(m); !strings.Contains(b, "key:0") {
			t.Errorf("the filter must survive z, border = %q", b)
		}
		if row := rawRow(m, "key:00399"); !reverseOn.MatchString(row) {
			t.Errorf("selection must survive z: %q", row)
		}
		if got := len(scans(f)); got != beforeScans {
			t.Errorf("scans = %d, want %d (no rescan on z)", got, beforeScans)
		}
	})
	t.Run("open key and its selection", func(t *testing.T) {
		m, f, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "j", "j", "enter", "j") // user:1042, second field selected
		before := traceOf(f)
		m = press(t, m, "z")
		if got := traceOf(f); !slices.Equal(got, before) {
			t.Fatalf("z sent commands: %v -> %v", before, got)
		}
		if !strings.Contains(screenLines(m)[1], "user:1042") || !strings.Contains(screen(m), "Ana") {
			t.Errorf("the open key must survive z:\n%s", screen(m))
		}
		if row := rawRow(m, "pro"); !reverseOn.MatchString(row) {
			t.Errorf("the value selection must survive z: %q", row)
		}
		m = press(t, m, "z")
		if got := traceOf(f); !slices.Equal(got, before) {
			t.Fatalf("z back sent commands: %v -> %v", before, got)
		}
		if b := topBorder(m); !strings.Contains(b, "user:1042") {
			t.Errorf("still the open key after z back, border = %q", b)
		}
		if row := rawRow(m, "pro"); !reverseOn.MatchString(row) {
			t.Errorf("the value selection must survive z back: %q", row)
		}
		// An open editor cannot be toggled from: it owns the keys and z
		// types into its text (TestMIN7_ZTypesIntoPromptsAndEditorAndIsInertInOverlays).
	})
}

// MIN-2..4, MIN-6: the minimal header is one line with host:port and dbN
// always, the unusual items only when unusual, and a warn/error flash at
// the right end. Info flashes and the padlock never show.
func TestMIN2_MIN4_MinimalHeaderContents(t *testing.T) {
	t.Run("master and normal: nothing unusual", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = resizeMode(t, m, 60, 12)
		if got, want := line0(m), " 127.0.0.1:6379 db0"; got != want {
			t.Errorf("header = %q, want %q", got, want)
		}
	})
	t.Run("replica only when replica", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, replicaInfoReply)
		m = resizeMode(t, m, 60, 12)
		if got, want := line0(m), " 127.0.0.1:6379 db0 replica"; got != want {
			t.Errorf("header = %q, want %q", got, want)
		}
	})
	t.Run("RO in place of the padlock", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{ReadOnly: true}, replicaInfoReply)
		m = resizeMode(t, m, 60, 12)
		if got, want := line0(m), " 127.0.0.1:6379 db0 replica RO"; got != want {
			t.Errorf("header = %q, want %q", got, want)
		}
		if strings.Contains(screen(m), "🔒") || strings.Contains(screen(m), "[RO]") {
			t.Errorf("minimal mode shows RO, never the padlock:\n%s", screen(m))
		}
	})
	t.Run("stale only after a failed refresh, flash at the right end", func(t *testing.T) {
		f2 := func(t *testing.T) (tea.Model, *executor.Fake, *clock) {
			return startModeClock(t, minimalDB(), app.Options{}, "")
		}
		m, f, c := f2(t)
		m = resizeMode(t, m, 60, 12)
		if strings.Contains(line0(m), "stale") {
			t.Fatalf("stale before any failure: %q", line0(m))
		}
		f.Script("INFO", executor.Reply{Err: errors.New("LOADING dataset")}, 0)
		m = c.fire(t, m, 5*time.Second)
		got := line0(m)
		if !strings.Contains(got, "stale") || !strings.HasSuffix(got, "⚠ INFO: LOADING dataset") {
			t.Errorf("header = %q, want stale and the warning flash at its right end", got)
		}
		if w := ansi.StringWidth(got); w != 60 {
			t.Errorf("header is %d cells, want the flash flush right at 60: %q", w, got)
		}
		if strings.Contains(got, "db0") && strings.Index(got, "db0") > strings.Index(got, "⚠") {
			t.Errorf("the flash must not come before the database title: %q", got)
		}
		f.Script("INFO", executor.Reply{Value: infoReply}, 0)
		m = c.fire(t, m, 5*time.Second)
		if strings.Contains(line0(m), "stale") {
			t.Errorf("a good refresh clears stale: %q", line0(m))
		}
	})
	t.Run("info flashes are hidden, warn and error are not", func(t *testing.T) {
		for level, tc := range map[flash.Level]struct {
			text, icon string
			shown      bool
		}{
			flash.Info:  {"copied", "ℹ", false},
			flash.Warn:  {"list capped", "⚠", true},
			flash.Error: {"boom failed", "✗", true},
		} {
			m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
			m = resizeMode(t, m, 60, 12)
			mm, _ := m.(app.Model).Show(flash.Message{Level: level, Text: tc.text})
			got := line0(mm)
			if tc.shown {
				if !strings.HasSuffix(got, tc.icon+" "+tc.text) {
					t.Errorf("level %v: header = %q, want it to end with the flash", level, got)
				}
			} else if strings.Contains(got, tc.text) || strings.Contains(got, tc.icon) {
				t.Errorf("level %v: header = %q, want no info flash", level, got)
			}
		}
	})
}

// MIN-6 cut rule (S1, one rule with or without a flash): host:port and
// dbN first, the flash reserved whole beside it, then unusual items whole
// in replica, RO, stale order stopping at the first that does not fit.
// Truncation happens only when the title alone exceeds that budget — here
// the long flash is cut to the room beside the intact title, and the
// unusual items are absent whole rather than cut mid-word.
func TestMIN6_NarrowHeaderKeepsDBTitleThenFlash(t *testing.T) {
	m, _, _ := startModeClock(t, minimalDB(), app.Options{ReadOnly: true}, replicaInfoReply)
	m = resizeMode(t, m, 40, 12)
	mm, _ := m.(app.Model).Show(flash.Message{Level: flash.Warn, Text: "list capped, narrow your filter"})
	got := line0(mm)
	if !strings.HasPrefix(got, " 127.0.0.1:6379 db0") {
		t.Errorf("header = %q, want host:port and db0 kept whole", got)
	}
	if strings.Contains(got, "replica") || strings.Contains(got, " RO") {
		t.Errorf("header = %q, want no unusual items beside a flash that leaves them no room", got)
	}
	if !strings.Contains(got, "⚠ list") || !strings.HasSuffix(got, "…") {
		t.Errorf("header = %q, want the flash present and cut with … at the right end", got)
	}
	if w := ansi.StringWidth(got); w != 40 {
		t.Errorf("header is %d cells, want 40: %q", w, got)
	}
}

// MIN-3: the command bar appears only after a write or an error, and only
// while a flash is front-of-queue. Flash expiry takes it away again.
func TestMIN3_CommandBarOnlyForWritesAndErrorsWhileFlashShows(t *testing.T) {
	t.Run("a successful read shows no bar", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "z")
		if lastLine(m) != "" || strings.Contains(screen(m), "PING") {
			t.Errorf("last line = %q, want no command bar after a read:\n%s", lastLine(m), screen(m))
		}
	})
	t.Run("a warning flash alone does not show a read's bar", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = resizeMode(t, m, 60, 12)
		mm, _ := m.(app.Model).Show(flash.Message{Level: flash.Warn, Text: "list capped"})
		if !strings.Contains(line0(mm), "list capped") {
			t.Fatalf("the warning must show: %q", line0(mm))
		}
		if lastLine(mm) != "" || strings.Contains(screen(mm), "PING") {
			t.Errorf("last line = %q, want no bar for a successful read", lastLine(mm))
		}
	})
	t.Run("a write shows the bar while its flash shows", func(t *testing.T) {
		d := minimalDB()
		m, f, c := startModeClock(t, d, app.Options{}, "")
		m = press(t, m, "z")
		m = typed(t, press(t, m, "a"), "fresh")
		m = press(t, m, "enter") // name -> chooser
		m = press(t, m, "enter") // string -> editor
		m = ctrlS(t, typed(t, m, "hello"))
		c.now = c.now.Add(400 * time.Millisecond) // past the editor dialog's grace
		m = press(t, m, "y")                      // SET fresh hello NX, "created fresh" info flash
		_ = f
		// The bar shows the last user command (the follow-up SCAN the create
		// rescans with, as in full mode); it is visible because the write's
		// flash is front-of-queue.
		if got := lastLine(m); !strings.Contains(got, "SCAN 0 COUNT 200") || !strings.Contains(got, "✓") {
			t.Errorf("command bar = %q, want it visible while the write's flash shows:\n%s", got, screen(m))
		}
		if strings.Contains(line0(m), "created") {
			t.Errorf("the info flash itself stays hidden: %q", line0(m))
		}
		m = c.fireWait(t, m, flash.InfoFor)
		if lastLine(m) != "" || strings.Contains(screen(m), "SCAN 0 COUNT 200") {
			t.Errorf("the bar must go when the flash expires:\n%s", screen(m))
		}
	})
	t.Run("an error shows the bar for its 6s flash", func(t *testing.T) {
		m, f, c := startModeClock(t, &db{Names: numbered(450)}, app.Options{}, "")
		m = press(t, m, "z")
		f.Script("SCAN", executor.Reply{Err: errors.New("LOADING dataset")}, 0)
		m = press(t, m, "m")
		if got := lastLine(m); !strings.Contains(got, "SCAN 200 COUNT 200") || !strings.Contains(got, "✗") {
			t.Errorf("command bar = %q, want the failed SCAN while its flash shows:\n%s", got, screen(m))
		}
		if !strings.HasSuffix(line0(m), "LOADING dataset") {
			t.Errorf("header = %q, want the error flash at its right end", line0(m))
		}
		m = c.fireWait(t, m, flash.ErrorFor)
		if strings.Contains(screen(m), "SCAN 200 COUNT 200") || strings.Contains(line0(m), "LOADING") {
			t.Errorf("bar and flash must both go after 6s:\n%s", screen(m))
		}
		if n := len(screenLines(m)); n != 24 {
			t.Errorf("screen has %d lines, want 24", n)
		}
	})
}

// MIN-5: short TTL everywhere in minimal mode (list and value titles, string
// and table), full form kept in full mode.
func TestMIN5_ShortTTLInListAndValueTitles(t *testing.T) {
	m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
	m = resizeMode(t, m, 60, 12)
	for key, want := range map[string]string{"session:abc123": "2h", "user:1042": "45s"} {
		row := rowWith(screen(m), key)
		if !strings.Contains(row, " "+want) && !strings.HasSuffix(strings.TrimSpace(row), want) {
			t.Errorf("%s row = %q, want short TTL %q", key, row, want)
		}
		if strings.Contains(row, "(") {
			t.Errorf("%s row = %q, want no full TTL hint in minimal mode", key, row)
		}
	}
	if row := rowWith(screen(m), "user:1"); strings.Contains(row, "(none)") {
		t.Errorf("user:1 row = %q, want - for no TTL", row)
	}
	// Full contrast and the value titles, at 80x24.
	m, _, _ = startModeClock(t, minimalDB(), app.Options{}, "")
	m = press(t, m, "enter") // session:abc123, a string
	if b := topBorder(m); !strings.Contains(b, "TTL 7200 (2h)") {
		t.Fatalf("full string title = %q", b)
	}
	m = press(t, m, "z")
	if ls := screenLines(m); !strings.Contains(ls[1], "session:abc123") || !strings.Contains(ls[1], "TTL 2h") || strings.Contains(screen(m), "7200") {
		t.Errorf("minimal string title line = %q:\n%s", ls[1], screen(m))
	}
	m = press(t, m, "z", "esc", "j", "j", "enter") // back, open the hash user:1042
	m = press(t, m, "z")
	if ls := screenLines(m); !strings.Contains(ls[1], "TTL 45s") || strings.Contains(screen(m), "45 (45s)") {
		t.Errorf("minimal table title line = %q:\n%s", ls[1], screen(m))
	}
}

// MIN-9: prompts show on the bottom line in minimal mode with the same text
// as in full mode; dialogs, the log and help keep their bordered boxes and
// content. (Help's z row names the mode z switches to, so that one row
// flips with the mode, as the log's `a` does.)
func TestMIN9_PromptsDialogsHelpLogSameInBothModes(t *testing.T) {
	prompt := func(keys ...string) (full string, mini string) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, keys...)
		full = strings.TrimSpace(screenLines(m)[len(screenLines(m))-2])
		m, _, _ = startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "z")
		m = press(t, m, keys...)
		mini = strings.TrimSpace(screenLines(m)[len(screenLines(m))-1])
		return full, mini
	}
	t.Run("command prompt", func(t *testing.T) {
		full, mini := prompt(":", "d", "b")
		if full != ":db█" || mini != full {
			t.Errorf("full %q minimal %q, want the same prompt text on the bottom line", full, mini)
		}
	})
	t.Run("filter prompt", func(t *testing.T) {
		full, mini := prompt("/", "u")
		if full != "/u█" || mini != full {
			t.Errorf("full %q minimal %q", full, mini)
		}
	})
	t.Run("ttl ask prompt", func(t *testing.T) {
		full, mini := prompt("t", "9")
		if full == "" || mini != full || !strings.HasPrefix(full, "TTL seconds for session:abc123: 9") {
			t.Errorf("full %q minimal %q", full, mini)
		}
	})
	t.Run("confirm dialog", func(t *testing.T) {
		mk := func(minimal bool) []string {
			m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
			if minimal {
				m = press(t, m, "z")
			}
			m = press(t, m, "d")
			return boxLines(m, "Confirm write")
		}
		full, mini := mk(false), mk(true)
		if len(full) == 0 || !slices.Equal(full, mini) {
			t.Errorf("confirm box differs:\nfull  %q\nminimal %q", full, mini)
		}
	})
	t.Run("command log", func(t *testing.T) {
		mk := func(minimal bool) []string {
			m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
			if minimal {
				m = press(t, m, "z")
			}
			m = press(t, m, "L")
			return boxLines(m, "Command log (session)")
		}
		full, mini := mk(false), mk(true)
		if len(full) == 0 || !slices.Equal(full, mini) {
			t.Errorf("log box differs:\nfull  %q\nminimal %q", full, mini)
		}
	})
	t.Run("help", func(t *testing.T) {
		mk := func(minimal bool) []string {
			m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
			if minimal {
				m = press(t, m, "z")
			}
			m = press(t, m, "?")
			return boxLines(m, "Help: keys list")
		}
		full, mini := mk(false), mk(true)
		withoutZ := func(ls []string) []string {
			var out []string
			for _, l := range ls {
				if !strings.HasPrefix(l, "z ") {
					out = append(out, l)
				}
			}
			return out
		}
		// The boxes are the same; minimal's taller frame area simply shows
		// more of the same rows before the box scrolls, so compare every
		// row full shows (all but its footer) as a prefix of minimal's.
		fw, mw := withoutZ(full), withoutZ(mini)
		if len(fw) == 0 || len(mw) < len(fw) || !slices.Equal(fw[:len(fw)-1], mw[:len(fw)-1]) || fw[len(fw)-1] != mw[len(mw)-1] {
			t.Errorf("help box differs beyond the z row and scroll:\nfull  %q\nminimal %q", full, mini)
		}
		joined := func(ls []string) string { return strings.Join(ls, "\n") }
		if !strings.Contains(joined(full), "z") || !strings.Contains(joined(full), "minimal mode") {
			t.Errorf("full help must list z minimal mode: %q", full)
		}
		if !strings.Contains(joined(mini), "full mode") {
			t.Errorf("minimal help must list z full mode: %q", mini)
		}
	})
}

// MIN-7: --minimal (Options.Minimal) starts minimal at any height, and the
// choice sticks across resizes until z.
func TestMIN7_MinimalOptionStartsMinimalAt40Rows(t *testing.T) {
	m, _, _ := startModeClock(t, minimalDB(), app.Options{Minimal: true}, "")
	m = resizeMode(t, m, 80, 40)
	if strings.Contains(screen(m), "╭") || line0(m) != " 127.0.0.1:6379 db0" {
		t.Fatalf("--minimal at 40 rows must be minimal:\n%s", screen(m))
	}
	if n := len(screenLines(m)); n != 40 {
		t.Errorf("screen has %d lines, want 40", n)
	}
	m = resizeMode(t, m, 60, 12)
	if strings.Contains(screen(m), "╭") {
		t.Errorf("explicit --minimal lost at 12 rows:\n%s", screen(m))
	}
	m = press(t, m, "z")
	if !strings.Contains(screen(m), "╭") {
		t.Errorf("z must leave --minimal's choice:\n%s", screen(m))
	}
}

// AC-23: at 60x12 (and with --minimal) tardis is minimal: no border, hint
// bar or counters, short TTL, replica/RO/stale/warning only when unusual.
func TestAC23_MinimalAt60x12WithFlag(t *testing.T) {
	m, _, _ := startModeClock(t, minimalDB(), app.Options{Minimal: true, ReadOnly: true}, replicaInfoReply)
	m = resizeMode(t, m, 60, 12)
	// The short mockup-(i) warning: replica and RO fit beside it whole
	// (the long capped text would take their place, see MIN6 narrow).
	mm, _ := m.(app.Model).Show(flash.Message{Level: flash.Warn, Text: "list capped"})
	got := screen(mm)
	for _, want := range []string{"127.0.0.1:6379 db0", "replica", "RO", "list capped", "▌session:abc123", "2h"} {
		if !strings.Contains(got, want) {
			t.Errorf("60x12 minimal lacks %q:\n%s", want, got)
		}
	}
	for _, hidden := range []string{"╭", "│", "Redis 7.4.1", "master", "keys 1204", "1.00M", "? help", "7200"} {
		if strings.Contains(got, hidden) {
			t.Errorf("60x12 minimal shows %q:\n%s", hidden, got)
		}
	}
	if n := len(screenLines(mm)); n != 12 {
		t.Errorf("screen has %d lines, want 12", n)
	}
}

// MIN-4: ? still opens help in minimal mode (checked in MIN9 above; here the
// hint bar's absence is what makes help the only shortcut list).
func TestMIN4_NoHintBarInMinimalButHelpOpens(t *testing.T) {
	m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
	m = resizeMode(t, m, 60, 12)
	if strings.Contains(screen(m), ":q quit") || strings.Contains(screen(m), "? help") {
		t.Errorf("minimal mode must hide the hint bar:\n%s", screen(m))
	}
	m = press(t, m, "?")
	if !strings.Contains(screen(m), "┌─ Help: keys list") {
		t.Errorf("? must still open help:\n%s", screen(m))
	}
	m = press(t, m, "esc")
	if strings.Contains(screen(m), "┌─ Help:") {
		t.Errorf("esc must close help:\n%s", screen(m))
	}
}

// ---- Review round: B1, B2, S1 and the MIN-9/routing nits ----

// B1: in minimal mode the value title takes a body row (frame.go), so the
// pane must plan for one row less or its last row is cut when scrolled to
// the bottom.
func TestMIN1_MinimalLongStringLastLineVisible(t *testing.T) {
	m, _, _ := startModeClock(t, stringDB(hundredLines), app.Options{}, "")
	m = resizeMode(t, m, 80, 12) // automatic minimal
	m = press(t, m, "enter", "G")
	if !strings.Contains(screen(m), "line 099") {
		t.Errorf("the last line of a long string is cut in minimal mode:\n%s", screen(m))
	}
	if n := len(screenLines(m)); n != 12 {
		t.Errorf("screen has %d lines, want 12", n)
	}
}

func TestMIN1_MinimalLongTableLastRowVisible(t *testing.T) {
	m, _, _ := startModeClock(t, bigHash(100), app.Options{}, "")
	m = resizeMode(t, m, 80, 12)
	m = press(t, m, "enter", "G")
	if !strings.Contains(screen(m), "f00099") || !strings.Contains(screen(m), "v00099") {
		t.Errorf("the last row of a long table is cut in minimal mode:\n%s", screen(m))
	}
}

func TestMIN1_ToggleToMinimalKeepsBottomRowVisible(t *testing.T) {
	for name, d := range map[string]*db{"string": stringDB(hundredLines), "table": bigHash(100)} {
		t.Run(name, func(t *testing.T) {
			last := "line 099"
			if name == "table" {
				last = "f00099"
			}
			m, _, _ := startModeClock(t, d, app.Options{}, "")
			m = press(t, m, "enter", "G") // full, selection/scroll at the bottom
			if !strings.Contains(screen(m), last) {
				t.Fatalf("setup: the bottom row is not shown in full mode:\n%s", screen(m))
			}
			m = press(t, m, "z") // minimal at the same 80x24
			if !strings.Contains(screen(m), last) {
				t.Errorf("the bottom row is lost on toggling to minimal:\n%s", screen(m))
			}
			m = press(t, m, "G") // re-scroll to the bottom in minimal mode
			if !strings.Contains(screen(m), last) {
				t.Errorf("the bottom row is cut after G in minimal mode:\n%s", screen(m))
			}
			m = press(t, m, "z") // and back: the top row is preserved, so a
			// smaller full viewport may push the bottom line out until G
			m = press(t, m, "G")
			if !strings.Contains(screen(m), last) {
				t.Errorf("the bottom row is lost on toggling back to full:\n%s", screen(m))
			}
		})
	}
}

// B2: the command-bar latch is per flash entry, not ambient state. A warn
// flash that is front while a write's flash queues behind it keeps the bar
// hidden; when the warn expires, the write's own entry brings the bar up
// even though a read (the write's follow-up rescan) is the last record by
// then.
func TestMIN3_BarLatchIsPerFlashCappedThenWrite(t *testing.T) {
	names := []string{"session:abc123", "user:1"}
	for i := 2; i < 10600; i++ {
		names = append(names, fmt.Sprintf("key:%05d", i))
	}
	d := &db{Names: names, TTLs: map[string]int64{"session:abc123": 7200}}
	m, _, c := startModeClock(t, d, app.Options{}, "")
	m = press(t, m, "z") // minimal at 80x24
	for i := 0; i < 60; i++ {
		m = press(t, m, "m")
	}
	if !strings.Contains(line0(m), "list capped") {
		t.Fatalf("setup: the capped warning must be front:\n%s", screen(m))
	}
	if strings.Contains(screen(m), "COUNT 200") {
		t.Fatalf("setup: no bar may show for the capped warning:\n%s", screen(m))
	}
	// A write while the warning is front: its flash queues behind it.
	m = typed(t, press(t, m, "a"), "fresh")
	m = press(t, m, "enter", "enter") // chooser -> editor
	m = ctrlS(t, typed(t, m, "hello"))
	c.now = c.now.Add(400 * time.Millisecond) // past the editor dialog's grace
	m = press(t, m, "y")                      // SET fresh hello NX; "created fresh" queues behind the warning
	if !strings.Contains(line0(m), "list capped") || strings.Contains(screen(m), "COUNT 200") {
		t.Fatalf("while the warning is front the bar must stay hidden:\n%s", screen(m))
	}
	m = c.fireWait(t, m, flash.InfoFor) // the warning expires; the write's flash comes front
	if got := lastLine(m); !strings.Contains(got, "SCAN 0 COUNT 200") {
		t.Errorf("command bar = %q, want it up for the write's flash after the warning expires:\n%s", got, screen(m))
	}
	if strings.Contains(line0(m), "created") {
		t.Errorf("the info flash itself stays hidden: %q", line0(m))
	}
}

// failedWrite drives a minimal session through a refused UNLINK whose
// error flash (6s) qualifies for the command bar, then expires it.
func failedWrite(t *testing.T) (tea.Model, *executor.Fake, *clock) {
	t.Helper()
	m, f, c := startModeClock(t, minimalDB(), app.Options{}, "")
	m = press(t, m, "z")
	f.Script("UNLINK", executor.Reply{Err: errors.New("ERR boom")}, 0)
	m = press(t, m, "d", "y")
	if got := lastLine(m); !strings.Contains(got, "UNLINK session:abc123") || !strings.Contains(got, "✗") {
		t.Fatalf("setup: the failed write must show the bar while its flash shows, bar = %q:\n%s", got, screen(m))
	}
	m = c.fireWait(t, m, flash.ErrorFor)
	if strings.Contains(screen(m), "UNLINK") {
		t.Fatalf("setup: the bar must be gone after the flash expires:\n%s", screen(m))
	}
	return m, f, c
}

// B2: a local flash (copy) after a write must not inherit the write's
// latch: the write's seq was consumed by its own flash.
func TestMIN3_CopyFlashAfterWriteShowsNoBar(t *testing.T) {
	m, _, _ := failedWrite(t)
	m = press(t, m, "y") // copy the key name: "copied" info flash
	if strings.Contains(screen(m), "UNLINK") || strings.Contains(line0(m), "copied") {
		t.Errorf("the copy flash must bring no command bar:\n%s", screen(m))
	}
	if lastLine(m) != "" {
		t.Errorf("last line = %q, want no command bar", lastLine(m))
	}
}

// B2: a validation flash after a write likewise brings no bar, though the
// error flash itself shows in the header.
func TestMIN3_ValidationFlashAfterWriteShowsNoBar(t *testing.T) {
	m, _, _ := failedWrite(t)
	m = press(t, m, "t", "x", "enter") // TTL ask with a non-number: BadTTL error flash
	if !strings.Contains(line0(m), "TTL must be whole seconds") {
		t.Fatalf("the validation flash must show: %q", line0(m))
	}
	if strings.Contains(screen(m), "UNLINK") || lastLine(m) != "" {
		t.Errorf("the validation flash must bring no command bar:\n%s", screen(m))
	}
}

// B2 decision: a confirmed raw write creates no flash in full mode (the
// raw pane and the always-visible bar are its feedback), so in minimal
// mode rawWrote pushes a short info flash (msg.RawDone) for successful
// raw writes only. Minimal hides the info flash in the header, but the
// per-flash latch attaches the command bar to that entry until it expires.
func TestMIN3_RawWriteShowsBarInMinimalOnly(t *testing.T) {
	t.Run("minimal", func(t *testing.T) {
		m, _, c := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "z")
		m = rawRun(t, m, "SET fresh v")
		m = press(t, m, "y") // confirm the raw write
		if got := lastLine(m); !strings.HasPrefix(strings.TrimSpace(got), "SET fresh v") {
			t.Fatalf("command bar = %q, want the raw write while its flash shows:\n%s", got, screen(m))
		}
		m = press(t, m, "esc") // close the raw pane; the bar stays with the flash
		if got := lastLine(m); !strings.HasPrefix(strings.TrimSpace(got), "SET fresh v") {
			t.Fatalf("after Esc the bar = %q, want the raw write still shown", got)
		}
		m = c.fireWait(t, m, flash.InfoFor)
		if strings.Contains(screen(m), "SET fresh v   ✓") {
			t.Errorf("the bar must go when the raw write's flash expires:\n%s", screen(m))
		}
	})
	t.Run("full pushes no flash", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = rawRun(t, m, "SET fresh v")
		m = press(t, m, "y", "esc")
		if b := topBorder(m); strings.Contains(b, "done") {
			t.Errorf("full mode must not gain a raw-write flash, border = %q", b)
		}
	})
}

// S1: one cut rule with or without a flash — whole items only, prefix
// order replica, RO, stale; only the host dbN title itself is truncated.
func TestMIN6_NarrowHeaderNoFlashCutsWholeItems(t *testing.T) {
	for _, tc := range []struct {
		w    int
		want string
	}{
		{30, " 127.0.0.1:6379 db0 replica RO"}, // both fit exactly
		{28, " 127.0.0.1:6379 db0 replica"},    // RO stops, whole
		{24, " 127.0.0.1:6379 db0"},            // replica stops, whole
		{20, " 127.0.0.1:6379 db0"},            // the title alone fits
	} {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{ReadOnly: true}, replicaInfoReply)
		m = resizeMode(t, m, tc.w, 12)
		if got := line0(m); got != tc.want {
			t.Errorf("%d cols: header = %q, want %q (whole items, dbN intact)", tc.w, got, tc.want)
		}
	}
	// Below the title's own width the title is the only thing truncated.
	m, _, _ := startModeClock(t, minimalDB(), app.Options{ReadOnly: true}, replicaInfoReply)
	m = resizeMode(t, m, 12, 12)
	got := line0(m)
	if got != " 127.0.0.1:…" {
		t.Errorf("12 cols: header = %q, want the title alone cut with … and no items", got)
	}
}

// MIN-9/routing nit: z is text in every prompt and the editor, and inert
// inside overlays; the mode (and therefore the screen) does not change.
func TestMIN7_ZTypesIntoPromptsAndEditorAndIsInertInOverlays(t *testing.T) {
	t.Run("command prompt", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, ":", "z")
		if !strings.Contains(screen(m), ":z█") || !strings.Contains(screen(m), "╭") {
			t.Errorf("z must type into the : prompt and change no mode:\n%s", screen(m))
		}
	})
	t.Run("filter prompt", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "/", "z")
		if !strings.Contains(screen(m), "/z█") || !strings.Contains(screen(m), "╭") {
			t.Errorf("z must type into the / prompt and change no mode:\n%s", screen(m))
		}
	})
	t.Run("ttl ask prompt", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "t", "z")
		ls := screenLines(m)
		if got := strings.TrimSpace(ls[len(ls)-2]); !strings.HasSuffix(got, ": z█") {
			t.Errorf("z must type into the t ask, prompt = %q", got)
		}
	})
	t.Run("editor", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "enter", "e", "z") // string editor of session:abc123 ("hello")
		lines := boxLines(m, "Edit session:abc123 (string)")
		found := false
		for _, l := range lines {
			found = found || strings.Contains(l, "helloz")
		}
		if !found {
			t.Errorf("z must type into the editor, box = %q:\n%s", lines, screen(m))
		}
	})
	t.Run("confirm dialog is inert", func(t *testing.T) {
		m, f, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		n := len(f.Records())
		m = press(t, m, "d", "z")
		if !hasDialog(m) || len(f.Records()) != n || !strings.Contains(screen(m), "╭") {
			t.Errorf("z in the confirm dialog must do nothing:\n%s", screen(m))
		}
		m = press(t, m, "esc")
		if !strings.Contains(screen(m), "╭") {
			t.Errorf("still full after the dialog:\n%s", screen(m))
		}
	})
	t.Run("help is inert", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "?", "z", "esc")
		if strings.Contains(screen(m), "┌─ Help:") || !strings.Contains(screen(m), "╭") {
			t.Errorf("z in help must neither toggle nor close it:\n%s", screen(m))
		}
	})
	t.Run("log is inert", func(t *testing.T) {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		m = press(t, m, "L", "z")
		if !strings.Contains(screen(m), "Command log (session)") {
			t.Fatalf("z in the log must do nothing:\n%s", screen(m))
		}
		m = press(t, m, "esc")
		if !strings.Contains(screen(m), "╭") {
			t.Errorf("still full after the log:\n%s", screen(m))
		}
	})
}

// MIN-9 nit: the editor and raw pane boxes carry the same title, content
// and footer in both modes (their boxes are taller in minimal mode only
// because the frame area is — no border or bars take rows there).
func TestMIN9_EditorAndRawPaneBoxesSameInBothModes(t *testing.T) {
	editorLines := func(minimal bool) []string {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		if minimal {
			m = press(t, m, "z")
		}
		m = press(t, m, "enter", "e")
		return boxLines(m, "Edit session:abc123 (string)")
	}
	full, mini := editorLines(false), editorLines(true)
	if len(full) == 0 || full[0] != "hello" || mini[0] != "hello" || full[len(full)-1] != mini[len(mini)-1] {
		t.Errorf("editor box differs:\nfull  %q\nminimal %q", full, mini)
	}
	rawLines := func(minimal bool) []string {
		m, _, _ := startModeClock(t, minimalDB(), app.Options{}, "")
		if minimal {
			m = press(t, m, "z")
		}
		m = rawRun(t, m, "PING")
		return boxLines(m, "raw command")
	}
	rfull, rmini := rawLines(false), rawLines(true)
	nonEmpty := func(ls []string) []string {
		var out []string
		for _, l := range ls {
			if l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	if !slices.Equal(nonEmpty(rfull), nonEmpty(rmini)) {
		t.Errorf("raw pane box content differs:\nfull  %q\nminimal %q", rfull, rmini)
	}
}
