package keys_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

func TestAC19_OpenDecidesWhatOpensInOnePlace(t *testing.T) {
	m, _ := started(t, testkit.Keyspace{
		Names: []string{"s", "mod"},
		Types: map[string]string{"mod": "ReJSON-RL"},
	})
	e, ok, cmd := m.Open()
	if !ok || e.Name != "s" || e.Type != "string" || cmd != nil {
		t.Errorf("Open on a string = %+v %v %v", e, ok, cmd != nil)
	}
	m = m.Resize(80, 12)
	m, _ = m.Act(keymap.MoveDown)
	e, ok, cmd = m.Open()
	if ok || cmd == nil {
		t.Fatalf("an unsupported key must not open and must say why: ok=%v cmd=%v", ok, cmd != nil)
	}
	if f, isFlash := cmd().(flash.Message); !isFlash || !strings.Contains(f.Text, "mod has an unsupported type") {
		t.Errorf("flash = %v", cmd())
	}
	empty, _ := started(t, testkit.Keyspace{})
	if _, ok, cmd := empty.Open(); ok || cmd != nil {
		t.Errorf("an empty list opens nothing silently: %v %v", ok, cmd != nil)
	}
}

func TestKEYS_TypeAndTTLColumnsFitTheirContentAndKeyGetsTheRest(t *testing.T) {
	m, _ := started(t, testkit.Keyspace{
		Names: []string{"session:1042", "user:1042"},
		Types: map[string]string{"user:1042": "hash"},
		TTLs:  map[string]int64{"user:1042": 7200},
	})
	m = m.Resize(46, 6)
	rows := strings.Split(ansi.Strip(m.View(true)), "\n")
	for _, r := range rows[:3] {
		if ansi.StringWidth(r) != 46 {
			t.Errorf("row %q is %d cells", r, ansi.StringWidth(r))
		}
	}
	// TYPE is 6 wide (string) and TTL 9 (-1 (none)): KEY has 46-6-9-4 = 27.
	if !strings.HasPrefix(rows[1], " session:1042"+strings.Repeat(" ", 27-12)+" string -1 (none)") {
		t.Errorf("the key name must not be cut when the columns fit their content: %q", rows[1])
	}
}
