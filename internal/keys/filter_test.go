package keys_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keys"
)

// world is a scripted keyspace: SCAN honours MATCH (a plain substring test
// for "*x*" patterns, anything else matches all) and TYPE; EXISTS looks the
// name up.
type world struct {
	names []string
	types map[string]string // default "string"
	ttls  map[string]int64  // default -1
	exist map[string]bool   // what EXISTS answers 1 for
}

func (w world) install(f *executor.Fake) {
	f.ScriptFunc("SCAN", func(args []any) executor.Reply {
		var match, typ string
		for i := 2; i+1 < len(args); i += 2 {
			switch fmt.Sprint(args[i]) {
			case "MATCH":
				match = fmt.Sprint(args[i+1])
			case "TYPE":
				typ = fmt.Sprint(args[i+1])
			}
		}
		page := []any{}
		for _, n := range w.names {
			if typ != "" && w.typeOf(n) != typ {
				continue
			}
			if strings.HasPrefix(match, "*") && strings.HasSuffix(match, "*") && !strings.Contains(n, strings.Trim(match, "*")) {
				continue
			}
			page = append(page, n)
		}
		return executor.Reply{Value: []any{"0", page}}
	})
	f.ScriptFunc("EXISTS", func(args []any) executor.Reply {
		if w.exist[fmt.Sprint(args[1])] {
			return executor.Reply{Value: int64(1)}
		}
		return executor.Reply{Value: int64(0)}
	})
	f.ScriptFunc("TYPE", func(args []any) executor.Reply { return executor.Reply{Value: w.typeOf(fmt.Sprint(args[1]))} })
	f.ScriptFunc("TTL", func(args []any) executor.Reply {
		if t, ok := w.ttls[fmt.Sprint(args[1])]; ok {
			return executor.Reply{Value: t}
		}
		return executor.Reply{Value: int64(-1)}
	})
	f.ScriptFunc("GETRANGE", func([]any) executor.Reply { return executor.Reply{Value: "abc"} })
}

func (w world) typeOf(n string) string {
	if t, ok := w.types[n]; ok {
		return t
	}
	return "string"
}

// settle runs cmd and every message it leads to; it returns the model and the
// flashes sent.
func settle(m keys.Model, cmd tea.Cmd) (keys.Model, []flash.Message) {
	var flashes []flash.Message
	pending := []tea.Cmd{cmd}
	for len(pending) > 0 {
		c := pending[0]
		pending = pending[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil:
		case tea.BatchMsg:
			pending = append(pending, msg...)
		case flash.Message:
			flashes = append(flashes, msg)
		default:
			var next tea.Cmd
			m, next = m.Update(msg)
			pending = append(pending, next)
		}
	}
	return m, flashes
}

func started(t *testing.T, w world) (keys.Model, *executor.Fake) {
	t.Helper()
	f := executor.NewFake(t)
	w.install(f)
	m := keys.New(f).Resize(80, 12)
	m, c := m.Start()
	m, _ = settle(m, c)
	return m, f
}

// sent lists the EXISTS and SCAN commands sent so far, in order.
func sent(f *executor.Fake) []string {
	var out []string
	for _, r := range f.Records() {
		if d := r.Display(); strings.HasPrefix(d, "SCAN ") || strings.HasPrefix(d, "EXISTS ") {
			out = append(out, d)
		}
	}
	return out
}

func setFilter(m keys.Model, f *executor.Fake, text string) (keys.Model, []string, []flash.Message) {
	before := len(sent(f))
	m, c := m.SetFilter(text)
	m, fl := settle(m, c)
	return m, sent(f)[before:], fl
}

func text(m keys.Model) string { return ansi.Strip(m.View()) }

func eq(a []string, b ...string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

func TestKEYS4_PlainTextIsWrappedInStars(t *testing.T) {
	m, f := started(t, world{names: []string{"user:1", "order:1"}})
	m, got, _ := setFilter(m, f, "user")
	if !eq(got, "EXISTS user", "SCAN 0 MATCH *user* COUNT 200") {
		t.Fatalf("sent %v", got)
	}
	if out := text(m); !strings.Contains(out, "user:1") || strings.Contains(out, "order:1") {
		t.Errorf("list not filtered:\n%s", out)
	}
}

func TestKEYS4_GlobCharactersAreSentAsIs(t *testing.T) {
	for _, pat := range []string{"user:*", "user:?", "user:[12]", `user\*`, "*"} {
		t.Run(pat, func(t *testing.T) {
			m, f := started(t, world{names: []string{"user:1"}})
			_, got, _ := setFilter(m, f, pat)
			if !eq(got, "SCAN 0 MATCH "+pat+" COUNT 200") {
				t.Errorf("sent %v, want the pattern as is and no EXISTS", got)
			}
		})
	}
}

func TestKEYS6_TypeTermAddsTypeToScan(t *testing.T) {
	w := world{names: []string{"user:1", "user:2", "plain"}, types: map[string]string{"user:1": "hash"}}
	for _, c := range []struct {
		filter string
		want   []string
	}{
		{"type:hash", []string{"SCAN 0 COUNT 200 TYPE hash"}},
		{"type:hash user:", []string{"EXISTS user:", "SCAN 0 MATCH *user:* COUNT 200 TYPE hash"}},
		{"user:* type:hash", []string{"SCAN 0 MATCH user:* COUNT 200 TYPE hash"}},
	} {
		t.Run(c.filter, func(t *testing.T) {
			m, f := started(t, w)
			m, got, _ := setFilter(m, f, c.filter)
			if !eq(got, c.want...) {
				t.Errorf("sent %v, want %v", got, c.want)
			}
			if out := text(m); !strings.Contains(out, "user:1") || strings.Contains(out, "user:2") {
				t.Errorf("only the hash should list:\n%s", out)
			}
		})
	}
}

func TestKEYS11_ExistingExactKeyIsPinnedOnce(t *testing.T) {
	w := world{
		names: []string{"aaa", "user", "user:1", "zzz"},
		types: map[string]string{"user": "hash"},
		ttls:  map[string]int64{"user": 7200},
		exist: map[string]bool{"user": true},
	}
	m, f := started(t, w)
	m, got, fl := setFilter(m, f, "user")
	if !eq(got, "EXISTS user", "SCAN 0 MATCH *user* COUNT 200") {
		t.Fatalf("EXISTS must come before SCAN: %v", got)
	}
	if len(fl) != 0 {
		t.Errorf("flashed %v for a key that exists", fl)
	}
	lines := strings.Split(text(m), "\n")
	if !strings.Contains(lines[1], "user ") || !strings.Contains(lines[1], "hash") || !strings.Contains(lines[1], "7200 (2h)") {
		t.Errorf("first row should be the pinned key with TYPE and TTL: %q", lines[1])
	}
	if n := strings.Count(text(m), " user "); n != 1 {
		t.Errorf("pinned key listed %d times:\n%s", n, text(m))
	}
	if !strings.Contains(text(m), "user:1") {
		t.Errorf("SCAN results missing:\n%s", text(m))
	}
}

func TestKEYS11_MissingExactKeyFlashesAndStillScans(t *testing.T) {
	m, f := started(t, world{names: []string{"user:1"}})
	m, got, fl := setFilter(m, f, "user")
	if !eq(got, "EXISTS user", "SCAN 0 MATCH *user* COUNT 200") {
		t.Fatalf("sent %v", got)
	}
	want := flash.Message{Level: flash.Info, Text: "key user does not exist (EXISTS → 0)"}
	if len(fl) != 1 || fl[0] != want {
		t.Errorf("flashes = %v, want [%v]", fl, want)
	}
	if !strings.Contains(text(m), "user:1") {
		t.Errorf("the wrapped SCAN should still list:\n%s", text(m))
	}
}

func TestKEYS11_ExistsErrorFlashesAndSkipsScan(t *testing.T) {
	m, f := started(t, world{})
	f.ScriptFunc("EXISTS", func([]any) executor.Reply { return executor.Reply{Err: fmt.Errorf("NOPERM")} })
	_, got, fl := setFilter(m, f, "user")
	if !eq(got, "EXISTS user") {
		t.Errorf("sent %v", got)
	}
	if len(fl) != 1 || fl[0].Level != flash.Error || fl[0].Text != "EXISTS failed: NOPERM" {
		t.Errorf("flashes = %v", fl)
	}
}

func TestKEYS8_CtrlRKeepsTheFilterAndLooksTheKeyUpAgain(t *testing.T) {
	m, f := started(t, world{names: []string{"user:1"}, exist: map[string]bool{"user": true}})
	m, _, _ = setFilter(m, f, "user")
	before := len(sent(f))
	m, c := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	settle(m, c)
	if got := sent(f)[before:]; !eq(got, "EXISTS user", "SCAN 0 MATCH *user* COUNT 200") {
		t.Errorf("after ctrl-r sent %v", got)
	}
	if m.Filter() != "user" {
		t.Errorf("Filter() = %q", m.Filter())
	}
}

func TestKEYS4_ClearingTheFilterRestartsUnfiltered(t *testing.T) {
	m, f := started(t, world{names: []string{"user:1", "order:1"}})
	m, _, _ = setFilter(m, f, "user")
	before := len(sent(f))
	m, c := m.ClearFilter()
	m, _ = settle(m, c)
	if got := sent(f)[before:]; !eq(got, "SCAN 0 COUNT 200") {
		t.Errorf("sent %v", got)
	}
	if out := text(m); !strings.Contains(out, "order:1") || m.Filter() != "" {
		t.Errorf("not unfiltered (%q):\n%s", m.Filter(), out)
	}
}

func TestKEYS11_PinRespectsTheTypeTerm(t *testing.T) {
	w := world{
		names: []string{"user", "user:1"},
		types: map[string]string{"user": "hash", "user:1": "hash"},
		exist: map[string]bool{"user": true},
	}
	t.Run("other type: no pin, a flash says what it is", func(t *testing.T) {
		m, f := started(t, w)
		m, got, fl := setFilter(m, f, "type:string user")
		if !eq(got, "EXISTS user", "SCAN 0 MATCH *user* COUNT 200 TYPE string") {
			t.Fatalf("sent %v", got)
		}
		if out := text(m); strings.Contains(out, "user ") {
			t.Errorf("a hash must not be pinned under type:string:\n%s", out)
		}
		want := flash.Message{Level: flash.Info, Text: "key user exists but is a hash"}
		if len(fl) != 1 || fl[0] != want {
			t.Errorf("flashes = %v, want [%v]", fl, want)
		}
	})
	t.Run("same type: pinned", func(t *testing.T) {
		m, f := started(t, w)
		m, _, fl := setFilter(m, f, "type:hash user")
		if rows := strings.Split(text(m), "\n"); !strings.Contains(rows[1], "user ") || len(fl) != 0 {
			t.Errorf("row 1 = %q, flashes %v", rows[1], fl)
		}
	})
}

func TestKEYS11_KeyGoneBeforeTypeIsTreatedAsMissing(t *testing.T) {
	for name, typ := range map[string]string{"TYPE none": "none", "empty TYPE": ""} {
		t.Run(name, func(t *testing.T) {
			m, f := started(t, world{exist: map[string]bool{"user": true}, types: map[string]string{"user": typ}})
			f.ScriptFunc("TYPE", func([]any) executor.Reply {
				if typ == "" {
					return executor.Reply{Err: fmt.Errorf("gone")}
				}
				return executor.Reply{Value: typ}
			})
			m, _, fl := setFilter(m, f, "user")
			want := flash.Message{Level: flash.Info, Text: "key user does not exist (EXISTS → 0)"}
			if len(fl) != 1 || fl[0] != want {
				t.Errorf("flashes = %v, want [%v]", fl, want)
			}
			if out := text(m); strings.Contains(out, "user") {
				t.Errorf("a vanished key must not be pinned:\n%s", out)
			}
		})
	}
}

func TestKEYS10_FilterPinsANonUTF8NameOnce(t *testing.T) {
	const name = "bin\xff1"
	m, f := started(t, world{names: []string{"bin\xff1", "plain"}, exist: map[string]bool{name: true}})
	m, got, _ := setFilter(m, f, name)
	if !eq(got, "EXISTS "+name, "SCAN 0 MATCH *"+name+"* COUNT 200") {
		t.Fatalf("raw bytes must be sent: %q", got)
	}
	out := text(m)
	if rows := strings.Split(out, "\n"); !strings.Contains(rows[1], `bin\xff1`) {
		t.Errorf("the name should be pinned, escaped, on row 1:\n%s", out)
	}
	if n := strings.Count(out, `bin\xff1`); n != 1 {
		t.Errorf("name listed %d times, want once (SCAN returns it too):\n%s", n, out)
	}
}

// A page that is late is dropped whole: its pin and its flash never show.
func TestKEYS11_LatePageOfAnOlderFilterShowsNeitherPinNorFlash(t *testing.T) {
	for name, older := range map[string]string{"pin": "aa", "flash": "ghost"} {
		t.Run(name, func(t *testing.T) {
			m, f := started(t, world{names: []string{"aa", "zz"}, exist: map[string]bool{"aa": true}})
			m, cmdA := m.SetFilter(older)
			late := cmdA() // A's reply is in flight...
			m, cmdB := m.SetFilter("zz")
			m, _ = settle(m, cmdB) // ...B settles first...
			m, c := m.Update(late) // ...then A arrives.
			if c != nil {
				if _, ok := c().(flash.Message); ok {
					t.Error("the late page flashed")
				}
			}
			if out := text(m); strings.Contains(out, "aa") || !strings.Contains(out, "zz") {
				t.Errorf("late pin shows:\n%s", out)
			}
			_ = f
		})
	}
}

func TestKEYS9_CapStillAppliesWithAFilter(t *testing.T) {
	m, fl := cappedWith(t, "k*", "")
	_ = m
	if len(fl) != 1 || fl[0].Level != flash.Warn || fl[0].Text != keys.CappedText {
		t.Errorf("flashes = %v", fl)
	}
}

// cappedWith lists filter over one SCAN reply of MaxKeys+50 names; exact, when
// not empty, is a name that exists.
func cappedWith(t *testing.T, filter, exact string) (keys.Model, []flash.Message) {
	t.Helper()
	names := make([]string, keys.MaxKeys+50)
	for i := range names {
		names[i] = "k" + strconv.Itoa(i)
	}
	f := executor.NewFake(t)
	world{exist: map[string]bool{exact: exact != ""}}.install(f)
	f.ScriptFunc("SCAN", func([]any) executor.Reply {
		page := make([]any, len(names))
		for i, n := range names {
			page[i] = n
		}
		return executor.Reply{Value: []any{"9", page}}
	})
	m, c := keys.New(f).Resize(80, 12).SetFilter(filter)
	return settle(m, c)
}

func TestKEYS9_PinCountsTowardTheCapAndIsListedOnce(t *testing.T) {
	m, fl := cappedWith(t, "k5", "k5")
	if len(fl) != 1 || fl[0].Text != keys.CappedText {
		t.Errorf("flashes = %v", fl)
	}
	rows := strings.Split(text(m), "\n")
	if !strings.Contains(rows[1], "k5 ") || !strings.Contains(rows[2], "k0 ") || !strings.Contains(rows[6], "k4 ") || !strings.Contains(rows[7], "k6 ") {
		t.Errorf("k5 should be pinned once, SCAN order after it:\n%s", strings.Join(rows, "\n"))
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	last := strings.Join(strings.Split(text(m), "\n"), "\n")
	if !strings.Contains(last, "k9999 ") || strings.Contains(last, "k10000 ") {
		t.Errorf("the list must hold exactly MaxKeys (last key k9999: the pin plus 9999 SCAN names):\n%s", last)
	}
}
