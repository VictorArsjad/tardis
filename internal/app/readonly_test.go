package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/guard"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/theme"
)

// startROThemed is startKeys in read-only mode under theme th at w x h.
func startROThemed(t *testing.T, d *db, th theme.Theme, w, h int) (tea.Model, *executor.Fake) {
	t.Helper()
	f := executor.NewFake(t)
	testkit.GuardValueReads(t, f)
	installDB(f, d)
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: noTick, Theme: th, ReadOnly: true})
	if c := m.Init(); c != nil {
		m, _ = run(t, m, c())
	}
	m, _ = run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	return m, f
}

// openRO opens the first key of d in read-only mode.
func openRO(t *testing.T, d *db) (tea.Model, *executor.Fake) {
	t.Helper()
	m, f := startGuard(t, d, true)
	return press(t, m, "enter"), f
}

func TestREAD1_WriteKeysAreHiddenAndFlashInTheKeysList(t *testing.T) {
	for _, key := range []string{"d", "a", "t", "p", "r"} {
		t.Run(key, func(t *testing.T) {
			m, f := startGuard(t, writeDB(), true)
			n := len(f.Records())
			hint, _ := bars(m)
			for _, hidden := range []string{"d delete", "a add", "t ttl", "p persist", "r rename"} {
				if strings.Contains(hint, hidden) {
					t.Errorf("hint bar shows %q:\n%s", hidden, hint)
				}
			}
			m = press(t, m, key)
			if s := screen(m); !strings.Contains(s, "read-only mode") {
				t.Errorf("pressing %q flashes nothing:\n%s", key, s)
			}
			if got := userSent(f, n); len(got) != 0 {
				t.Errorf("pressing %q sent %v", key, got)
			}
			if hasDialog(m) {
				t.Errorf("pressing %q opened a dialog:\n%s", key, screen(m))
			}
		})
	}
	// e has no row in the keys list: nothing to flash, and nothing sent.
	m, f := startGuard(t, writeDB(), true)
	n := len(f.Records())
	press(t, m, "e")
	if got := userSent(f, n); len(got) != 0 {
		t.Errorf("e sent %v", got)
	}
}

func TestREAD1_WriteKeysFlashInEveryValueView(t *testing.T) {
	views := []struct {
		name string
		d    *db
		keys []string // the write keys this view has rows for
	}{
		{"string", &db{Names: []string{"s"}, Values: map[string]string{"s": "hello"}}, []string{"e", "t", "p", "r"}},
		{"hash", hashDB(profile()...), []string{"e", "a", "d", "t", "p", "r"}},
		{"list", listDB("a", "b"), []string{"e", "a", "d", "t", "p", "r"}},
		{"set", setDB("a", "b"), []string{"e", "a", "d", "t", "p", "r"}},
		{"zset", zsetDB(testkit.ZMember{Member: "a", Score: "1"}), []string{"e", "a", "d", "t", "p", "r"}},
		{"stream", streamDB(orders()...), []string{"t", "p", "r"}},
	}
	for _, v := range views {
		for _, key := range v.keys {
			t.Run(v.name+"/"+key, func(t *testing.T) {
				m, f := openRO(t, v.d)
				n := len(f.Records())
				hint, _ := bars(m)
				for _, hidden := range []string{"e edit", "a add", "d delete", "t ttl", "p persist", "r rename"} {
					if strings.Contains(hint, hidden) {
						t.Errorf("hint bar shows %q:\n%s", hidden, hint)
					}
				}
				m = press(t, m, key)
				if s := screen(m); !strings.Contains(s, "read-only mode") {
					t.Errorf("%s pressing %q flashes nothing:\n%s", v.name, key, s)
				}
				if got := userSent(f, n); len(got) != 0 {
					t.Errorf("%s pressing %q sent %v", v.name, key, got)
				}
				if strings.Contains(screen(m), "Confirm write") || strings.Contains(screen(m), "Editor") {
					t.Errorf("%s pressing %q opened a write dialog:\n%s", v.name, key, screen(m))
				}
			})
		}
	}
}

func TestREAD1_HelpHidesWriteKeysAndSaysWhy(t *testing.T) {
	m, _ := startGuard(t, writeDB(), true)
	m = press(t, m, "?")
	s := screen(m)
	if !strings.Contains(flat(m), "read-only mode: write keys are off") {
		t.Errorf("help lacks the read-only note:\n%s", s)
	}
	for _, gone := range []string{"delete key", "add key", "set TTL", "rename key"} {
		if strings.Contains(s, gone) {
			t.Errorf("help still lists %q:\n%s", gone, s)
		}
	}
}

func TestREAD1_ReadKeysStillWorkInReadOnlyMode(t *testing.T) {
	m, _ := startGuard(t, writeDB(), true)
	m = press(t, m, "j") // move in the keys list
	if hint, _ := bars(m); !strings.Contains(hint, "j/k move") {
		t.Errorf("hint bar lost read keys: %q", hint)
	}
	m = press(t, m, "/")
	if hint, _ := bars(m); !strings.Contains(hint, "/") {
		t.Errorf("filter prompt did not open: %q", hint)
	}
	m = press(t, m, "esc", "enter", "f", "o", "m", "?", "esc")
	if s := screen(m); !strings.Contains(s, "session:9") { // j moved the selection there, and Enter opened it
		t.Errorf("keys list broken after read keys:\n%s", s)
	}
}

func TestREAD2_RawWritesAreRefusedWithTheCommandNamed(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, true)
	f.Script("TTL", executor.Reply{Value: int64(5)}, 0)
	f.ScriptFunc("COMMAND", func(args []any) executor.Reply { // only NEWWRITE is a server-flagged write
		name, _ := args[2].(string)
		if name == "newwrite" {
			return cmdInfoReply(name, "write", "denyoom", "fast")
		}
		if name == "ttl" {
			return cmdInfoReply(name, "readonly", "fast")
		}
		return executor.Reply{Value: []any{nil}} // the server does not have the command
	})
	n := len(f.Records())
	for _, line := range []string{
		"SET k v", "DEL k", "FLUSHDB", "FLUSHALL", "LPUSH l a", "SUNIONSTORE d a b",
		"PUBLISH c m", "FOO k", "NEWWRITE l a",
	} {
		m = rawRun(t, m, line)
		name, _, _ := strings.Cut(line, " ")
		want := "✗ read-only mode: " + name + " would change data"
		if !strings.Contains(flat(m), want) {
			t.Errorf("%s: screen lacks %q:\n%s", line, want, screen(m))
		}
		if strings.Contains(screen(m), "Confirm write") || strings.Contains(screen(m), "Type db") {
			t.Errorf("%s opened a confirm dialog:\n%s", line, screen(m))
		}
	}
	// SORT ... STORE is refused too (as a heavy command), PUBLISH and EVAL alike.
	for _, line := range []string{"SORT l STORE d", "EVAL 'return 1' 0"} {
		m = rawRun(t, m, line)
		if got := userSent(f, n); len(got) != 0 {
			t.Errorf("%s was sent: %v", line, got)
		}
	}
	var refused int
	for _, r := range f.Records()[n:] {
		if r.Refused() {
			refused++
		}
	}
	if refused < 9 {
		t.Errorf("%d refused records, want at least 9 (the log shows the refusals)", refused)
	}
	// A read-only refusal is a guard refusal, never a server denial: it must
	// not mark any capability unavailable (CAP-1 counts server replies only).
	if strings.Contains(screen(m), "unavailable") {
		t.Errorf("a read-only refusal marked a capability:\n%s", screen(m))
	}
	m = rawRun(t, m, "TTL k") // reads still run
	if got := userSent(f, n); len(got) != 1 || got[0] != "TTL k" {
		t.Errorf("read after refusals: sent %v:\n%s", got, screen(m))
	}
}

func TestREAD2_GuardRefusesEveryWriteKind(t *testing.T) {
	g := guard.Guard{ReadOnly: true}
	for _, line := range []string{
		"SET k v", "DEL k", "FLUSHDB", "FLUSHALL", "LPUSH l a", "HSET h f v", "SADD s a",
		"ZADD z 1 a", "XADD s * f v", "SUNIONSTORE d a b", "SDIFFSTORE d a b", "ZINTERSTORE d 1 a",
		"GEOSEARCHSTORE d a BYRADIUS", "PUBLISH c m", "FOO k", "EXPIRE k 5", "RENAME a b",
		"SORT l STORE d", "EVAL return 1 0", "READONLY",
	} {
		v := guardClassifyRO(g, line)
		if v.Kind != guard.Refuse {
			t.Errorf("%q: %+v, want Refuse", line, v)
		}
	}
	// A server-flagged write (COMMAND INFO says write): refused in read-only mode.
	g2 := guard.Guard{ReadOnly: true, Info: map[string]guard.Info{
		"newwrite": {State: guard.InfoOK, Write: true},
	}}
	if v := g2.Classify([]string{"NEWWRITE", "l", "a"}); v.Kind != guard.Refuse || v.Reason != "read-only mode: NEWWRITE would change data" {
		t.Errorf("server-flagged write: %+v", v)
	}
}

// guardClassifyRO mirrors the app: a NeedInfo answer is retried as unavailable.
func guardClassifyRO(g guard.Guard, line string) guard.Verdict {
	args := strings.Fields(line)
	v := g.Classify(args)
	if v.Kind == guard.NeedInfo {
		g.Info = map[string]guard.Info{strings.ToLower(v.Lookup): {State: guard.InfoUnavailable}}
		v = g.Classify(args)
	}
	return v
}

func TestREAD3_HEAD4_HeaderPadlockUnicodeAndASCII(t *testing.T) {
	uni, _ := startROThemed(t, writeDB(), theme.Theme{NoColor: true}, 80, 24)
	if s := screen(uni); !strings.Contains(s, "db0 🔒") {
		t.Errorf("unicode header lacks the padlock:\n%s", s)
	}
	asc, _ := startROThemed(t, writeDB(), theme.Theme{NoColor: true, ASCII: true}, 80, 24)
	if s := screen(asc); !strings.Contains(s, "db0 [RO]") || strings.Contains(s, "🔒") {
		t.Errorf("ascii header lacks [RO]:\n%s", s)
	}
	// Normal mode: no padlock anywhere.
	f := executor.NewFake(t)
	installDB(f, writeDB())
	var m tea.Model = app.New(f, app.Options{Addr: "127.0.0.1:6379", Clock: noTick})
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if s := screen(m); strings.Contains(s, "🔒") || strings.Contains(s, "[RO]") {
		t.Errorf("padlock shown without read-only mode:\n%s", s)
	}
}

// S1 decision: read-only wins over capabilities. In read-only mode the flash
// is always "read-only mode" (ReadOnlyBlocked), whatever caps say — caps
// never pre-empt the mode. The rows are likewise hidden in read-only mode
// even when a capability is also missing (state() checks Write+ReadOnly
// first).
func TestREAD1_ReadOnlyWinsOverCaps(t *testing.T) {
	reasons := map[string]string{
		string(caps.Unlink):  "ERR unknown command 'UNLINK'",
		string(caps.Expire):  "ERR unknown command 'EXPIRE'",
		string(caps.Persist): "ERR unknown command 'PERSIST'",
		string(caps.Set):     "ERR unknown command 'SET'",
		string(caps.HSet):    "ERR unknown command 'HSET'",
		string(caps.RPush):   "ERR unknown command 'RPUSH'",
		string(caps.SAdd):    "ERR unknown command 'SADD'",
		string(caps.ZAdd):    "ERR unknown command 'ZADD'",
	}
	for _, key := range []string{"d", "t", "a"} {
		for name, caps := range map[string]map[string]string{"caps denied": reasons, "caps empty": nil} {
			if a, ok := keymap.Match(keymap.KeysList, keymap.Ctx{ReadOnly: true, Caps: caps}, key); !ok || a != keymap.ReadOnlyBlocked {
				t.Errorf("%s %s in read-only mode = %v, %v; want ReadOnlyBlocked", name, key, a, ok)
			}
		}
	}
}

// S2 (defense in depth): the save/send/choose rows of the editor, confirm and
// chooser views are write rows too, so in read-only mode they are excluded
// from Routes and Match reports ReadOnlyBlocked for their keys (the overlay
// handlers then no-op on an action they do not handle).
func TestREAD1_WriteRowsOfOverlayViewsAreHiddenInReadOnlyMode(t *testing.T) {
	views := []struct {
		view   keymap.View
		key    string
		action keymap.Action
	}{
		{keymap.Editor, "ctrl+s", keymap.EditSave},
		{keymap.Confirm, "y", keymap.ConfirmYes},
		{keymap.Chooser, "enter", keymap.ChooseOK},
	}
	for _, v := range views {
		if a, ok := keymap.Match(v.view, keymap.Ctx{}, v.key); !ok || a != v.action {
			t.Errorf("%v %q normally = %v, %v; want %v", v.view, v.key, a, ok, v.action)
		}
		if a, ok := keymap.Match(v.view, keymap.Ctx{ReadOnly: true}, v.key); !ok || a != keymap.ReadOnlyBlocked {
			t.Errorf("%v %q in read-only mode = %v, %v; want ReadOnlyBlocked", v.view, v.key, a, ok)
		}
		for _, r := range keymap.Routes(v.view, keymap.Ctx{ReadOnly: true}) {
			if r.Action == v.action {
				t.Errorf("%v: %q row (%v) still routes in read-only mode", v.view, v.key, v.action)
			}
		}
	}
}

func TestREAD4_NoRuntimeToggle(t *testing.T) {
	for _, c := range keymap.Commands() {
		if strings.Contains(strings.ToLower(c), "readonly") || strings.Contains(strings.ToLower(c), "read-only") {
			t.Errorf("internal command %q toggles read-only mode", c)
		}
	}
	// RO mode: a raw :READONLY is the Redis replica command; the guard refuses it
	// as connection state, and the mode does not change.
	m, f := startGuard(t, writeDB(), true)
	m = rawRun(t, m, "READONLY")
	if !strings.Contains(flat(m), "not available in tardis v1") {
		t.Errorf("raw READONLY not refused as connection state:\n%s", screen(m))
	}
	n := len(f.Records())
	m = press(t, m, "esc", "d") // out of the raw pane, then the write key again
	if !strings.Contains(screen(m), "read-only mode") || len(userSent(f, n)) != 0 {
		t.Errorf("mode changed after raw READONLY:\n%s", screen(m))
	}
	// Normal mode: raw READONLY does not turn read-only on either.
	m2, _ := startGuard(t, writeDB(), false)
	m2 = rawRun(t, m2, "READONLY")
	m2 = press(t, m2, "esc", "d")
	if !hasDialog(m2) {
		t.Errorf("normal mode lost its delete dialog after raw READONLY:\n%s", screen(m2))
	}
}

func TestREAD5_RawWriteToAReplicaFlashes(t *testing.T) {
	m, f := startGuard(t, &db{Names: numbered(1)}, false)
	f.ScriptFunc("SET", func([]any) executor.Reply {
		return executor.Reply{Err: errors.New("READONLY You can't write against a read only replica.")}
	})
	m = press(t, m, "j")
	m = rawRun(t, m, "SET k v")
	m = press(t, m, "y") // confirm the raw write
	s := screen(m)
	if !strings.Contains(s, "READONLY: this is a read-only replica") {
		t.Errorf("no replica flash:\n%s", s)
	}
	if !strings.Contains(s, "READONLY You can't write") {
		t.Errorf("raw pane lost the server error:\n%s", s)
	}
}

// The trace check below classifies what was sent with guard.IsWrite, the
// guard's own built-in table. For the raw path that is near-tautological (the
// guard refuses by the same table), so the real proof there is the refusal
// test above and the real-server integration test; here the shortcut keys are
// the point: no key-driven write (UNLINK, EXPIRE, HSET, …) may be sent at all.
func TestAC15_NoWriteCommandIsSentInReadOnlyMode(t *testing.T) {
	views := []struct {
		name string
		d    *db
	}{
		{"keys", writeDB()},
		{"string", &db{Names: []string{"s"}, Values: map[string]string{"s": "hello"}}},
		{"hash", hashDB(profile()...)},
		{"list", listDB("a", "b")},
		{"set", setDB("a", "b")},
		{"zset", zsetDB(testkit.ZMember{Member: "a", Score: "1"})},
		{"stream", streamDB(orders()...)},
	}
	for _, v := range views {
		t.Run(v.name, func(t *testing.T) {
			m, f := startGuard(t, v.d, true)
			// Every write key of the keys list, then of the value view.
			m = press(t, m, "d", "a", "t", "p", "r", "e")
			m = press(t, m, "enter", "e", "a", "d", "t", "p", "r")
			// And the raw prompt's writes.
			for _, line := range []string{"SET k v", "DEL k", "FLUSHDB", "LPUSH l a", "HSET h f v"} {
				m = rawRun(t, m, line)
			}
			for _, r := range f.Records() {
				if !r.Sent() {
					continue
				}
				if guard.IsWrite(strings.Fields(r.Display())) {
					t.Errorf("%s: write command sent in read-only mode: %s", v.name, r.Display())
				}
			}
		})
	}
}

func TestGolden_ReadOnly(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		t.Run(fmt.Sprintf("header_unicode_%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _ := startROThemed(t, writeDB(), theme.Theme{NoColor: true}, size[0], size[1])
			testkit.Golden(t, fmt.Sprintf("testdata/readonly_header_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
		t.Run(fmt.Sprintf("header_ascii_%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _ := startROThemed(t, writeDB(), theme.Theme{NoColor: true, ASCII: true}, size[0], size[1])
			testkit.Golden(t, fmt.Sprintf("testdata/readonly_header_ascii_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
		t.Run(fmt.Sprintf("help_%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _ := startROThemed(t, writeDB(), theme.Theme{NoColor: true}, size[0], size[1])
			m = press(t, m, "?")
			testkit.Golden(t, fmt.Sprintf("testdata/readonly_help_%dx%d.golden", size[0], size[1]), screen(m)+"\n")
		})
	}
	t.Run("flash_80x24", func(t *testing.T) {
		m, _ := startROThemed(t, writeDB(), theme.Theme{NoColor: true}, 80, 24)
		m = press(t, m, "d")
		testkit.Golden(t, "testdata/readonly_flash_80x24.golden", screen(m)+"\n")
	})
	t.Run("raw_refused_80x24", func(t *testing.T) {
		m, _ := startROThemed(t, writeDB(), theme.Theme{NoColor: true}, 80, 24)
		m = rawRun(t, m, "SET a b")
		testkit.Golden(t, "testdata/readonly_raw_80x24.golden", screen(m)+"\n")
	})
	t.Run("raw_refused_120x40", func(t *testing.T) {
		m, _ := startROThemed(t, writeDB(), theme.Theme{NoColor: true}, 120, 40)
		m = rawRun(t, m, "SET a b")
		testkit.Golden(t, "testdata/readonly_raw_120x40.golden", screen(m)+"\n")
	})
}
