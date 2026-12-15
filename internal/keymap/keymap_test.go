package keymap_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/keymap"
)

func keysOf(rs []keymap.Row) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Key)
	}
	return out
}

func TestHELP3_OnlyKeysValidInTheViewAppear(t *testing.T) {
	keysList := strings.Join(keysOf(keymap.For(keymap.KeysList, keymap.Ctx{})), " ")
	value := strings.Join(keysOf(keymap.For(keymap.ValuePane, keymap.Ctx{})), " ")
	hasSlash := func(s string) bool { return slices.Contains(strings.Fields(s), "/") }
	if !hasSlash(keysList) || hasSlash(value) {
		t.Errorf("`/` is a keys-list key: list %q value %q", keysList, value)
	}
	if !strings.Contains(value, "Esc") || !strings.Contains(keysList, "?") || !strings.Contains(value, "?") {
		t.Errorf("value %q", value)
	}
	if strings.Contains(keysList, "Esc") {
		t.Errorf("Esc does nothing in the keys list without a filter: %q", keysList)
	}
	withFilter := strings.Join(keysOf(keymap.For(keymap.KeysList, keymap.Ctx{Filter: true})), " ")
	if !strings.Contains(withFilter, "Esc") {
		t.Errorf("Esc clears an active filter: %q", withFilter)
	}
}

// MIN-7: z toggles minimal mode in the keys list and the value pane. Two
// When-gated rows (like the log's `a`) so help says what z will do now.
func TestMIN7_ZToggleRowsAndRouting(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		if a, ok := keymap.Match(v, keymap.Ctx{}, "z"); !ok || a != keymap.ToggleMinimal {
			t.Errorf("%v z in full mode = %v, %v; want ToggleMinimal", v, a, ok)
		}
		if a, ok := keymap.Match(v, keymap.Ctx{Minimal: true}, "z"); !ok || a != keymap.ToggleMinimal {
			t.Errorf("%v z in minimal mode = %v, %v; want ToggleMinimal", v, a, ok)
		}
		if r := rowFor(t, v, keymap.Ctx{}, "minimal mode"); r.Key != "z" || r.Redis != "none" {
			t.Errorf("%v full-mode z row = %+v", v, r.Binding)
		}
		if r := rowFor(t, v, keymap.Ctx{Minimal: true}, "full mode"); r.Key != "z" || r.Redis != "none" {
			t.Errorf("%v minimal-mode z row = %+v", v, r.Binding)
		}
	}
	shown := func(c keymap.Ctx, label string) bool {
		for _, r := range keymap.For(keymap.KeysList, c) {
			if r.Label == label {
				return true
			}
		}
		return false
	}
	if shown(keymap.Ctx{}, "full mode") || shown(keymap.Ctx{Minimal: true}, "minimal mode") {
		t.Error("only the row for the mode z switches to may be listed")
	}
	// z is not a write and works in read-only mode.
	if a, ok := keymap.Match(keymap.KeysList, keymap.Ctx{ReadOnly: true}, "z"); !ok || a != keymap.ToggleMinimal {
		t.Errorf("z in read-only mode = %v, %v", a, ok)
	}
}

func TestHELP2_HintLineIsGeneratedFromTheTable(t *testing.T) {
	got := keymap.HintLine(keymap.KeysList, keymap.Ctx{}, 0)
	want := "j/k move  Enter open  / filter  a add  d delete  t ttl  p persist  r rename  y copy  z minimal  : command  ? help  :q quit"
	if got != want {
		t.Errorf("hint line = %q, want %q", got, want)
	}
}

// Every listed row names its key, label and Redis command; every row routes.
func TestHELP2_EveryRowIsCompleteAndRoutable(t *testing.T) {
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		for _, r := range keymap.For(v, keymap.Ctx{Filter: true}) {
			if r.Key == "" || r.Label == "" || r.Redis == "" {
				t.Errorf("incomplete row %+v", r.Binding)
			}
			if len(r.Keys) == 0 && r.Command == "" && !r.HardWired {
				t.Errorf("row %q has no key, no command and is not hard-wired", r.Key)
			}
		}
	}
}

func TestHELP2_MatchFindsTheActionOfAKeyInItsView(t *testing.T) {
	for _, tc := range []struct {
		v    keymap.View
		c    keymap.Ctx
		key  string
		want keymap.Action
		ok   bool
	}{
		{keymap.KeysList, keymap.Ctx{}, "j", keymap.MoveDown, true},
		{keymap.KeysList, keymap.Ctx{}, "down", keymap.MoveDown, true},
		{keymap.KeysList, keymap.Ctx{}, "enter", keymap.Open, true},
		{keymap.KeysList, keymap.Ctx{}, "?", keymap.Help, true},
		{keymap.KeysList, keymap.Ctx{}, "esc", keymap.None, false},
		{keymap.KeysList, keymap.Ctx{Filter: true}, "esc", keymap.ClearFilter, true},
		{keymap.ValuePane, keymap.Ctx{}, "esc", keymap.Back, true},
		{keymap.ValuePane, keymap.Ctx{}, "/", keymap.None, false},
		{keymap.ValuePane, keymap.Ctx{}, "j", keymap.ScrollDown, true},
		{keymap.ValuePane, keymap.Ctx{}, "k", keymap.ScrollUp, true},
		{keymap.ValuePane, keymap.Ctx{}, "g", keymap.ScrollTop, true},
		{keymap.ValuePane, keymap.Ctx{}, "G", keymap.ScrollBottom, true},
		{keymap.ValuePane, keymap.Ctx{}, "f", keymap.CycleFormat, true},
		{keymap.ValuePane, keymap.Ctx{}, "m", keymap.ValueMore, true},
		{keymap.KeysList, keymap.Ctx{}, "f", keymap.None, false},
		{keymap.KeysList, keymap.Ctx{}, "x", keymap.None, false},
	} {
		got, ok := keymap.Match(tc.v, tc.c, tc.key)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Match(%v, %+v, %q) = %v, %v; want %v, %v", tc.v, tc.c, tc.key, got, ok, tc.want, tc.ok)
		}
	}
}

func TestHELP2_HintLineDropsWholeEntriesAndKeepsHelp(t *testing.T) {
	full := keymap.HintLine(keymap.KeysList, keymap.Ctx{}, 0)
	entries := strings.Split(full, "  ")
	for w := 1; w <= len(full)+2; w++ {
		got := keymap.HintLine(keymap.KeysList, keymap.Ctx{}, w)
		if ansi.StringWidth(got) > w {
			t.Errorf("width %d: %q is %d cells", w, got, ansi.StringWidth(got))
		}
		if got == "" {
			continue
		}
		for _, e := range strings.Split(got, "  ") {
			found := false
			for _, f := range entries {
				found = found || e == f
			}
			if !found {
				t.Errorf("width %d: %q is not a whole entry of %q", w, e, full)
			}
		}
		if w >= len("? help") && !strings.Contains(got, "? help") {
			t.Errorf("width %d: ? help was dropped: %q", w, got)
		}
	}
	if got := keymap.HintLine(keymap.KeysList, keymap.Ctx{}, 30); got != "j/k move  Enter open  ? help" {
		t.Errorf("width 30: %q", got)
	}
}

func TestHELP2_CommandsAreTheNamesTheColonPromptCompletes(t *testing.T) {
	got := strings.Join(keymap.Commands(), "|")
	if got != "db |q" {
		t.Errorf("Commands() = %q", got)
	}
}

// The value pane's m is not only for strings: its row is type-neutral and
// names every command it can send.
func TestVIEW4_TheValueMoreRowIsTypeNeutral(t *testing.T) {
	for _, r := range keymap.For(keymap.ValuePane, keymap.Ctx{}) {
		if r.Key != "m" {
			continue
		}
		if r.Label != "load more" || r.Redis != "GETRANGE key <start> <end> / HSCAN|SSCAN key <cursor> COUNT 1000 / LRANGE|ZRANGE key <start> <end> / XRANGE|XREVRANGE key <id> + COUNT 100" {
			t.Errorf("m row = %q, %q", r.Label, r.Redis)
		}
		return
	}
	t.Error("no m row")
}

// The write keys of the keys list and the value pane (ticket 15): d t p r
// change data, y does not; d is not a value pane key (element delete is
// tickets 16 and 17). In read-only mode (READ-1) the write keys match nothing.
func TestREAD1_EDIT_KeyActionsAreWriteKeysAndHiddenInReadOnlyMode(t *testing.T) {
	for _, c := range []struct {
		view keymap.View
		key  string
		want keymap.Action
		cmd  string
	}{
		{keymap.KeysList, "d", keymap.Delete, "UNLINK"},
		{keymap.KeysList, "t", keymap.SetTTL, "EXPIRE"},
		{keymap.KeysList, "p", keymap.Persist, "PERSIST"},
		{keymap.KeysList, "r", keymap.Rename, "RENAMENX"},
		{keymap.ValuePane, "t", keymap.SetTTL, "EXPIRE"},
		{keymap.ValuePane, "p", keymap.Persist, "PERSIST"},
		{keymap.ValuePane, "r", keymap.Rename, "RENAMENX"},
	} {
		if a, ok := keymap.Match(c.view, keymap.Ctx{}, c.key); !ok || a != c.want {
			t.Errorf("%v %s = %v, %v", c.view, c.key, a, ok)
		}
		if a, ok := keymap.Match(c.view, keymap.Ctx{ReadOnly: true}, c.key); !ok || a != keymap.ReadOnlyBlocked {
			t.Errorf("%v %s in read-only mode = %v, %v; want ReadOnlyBlocked", c.view, c.key, a, ok)
		}
		found := false
		for _, r := range keymap.For(c.view, keymap.Ctx{}) {
			if slices.Contains(r.Keys, c.key) && r.Action == c.want {
				found = true
				if !r.Write || !strings.Contains(r.Redis, c.cmd) {
					t.Errorf("%v %s row: Write %v, Redis %q", c.view, c.key, r.Write, r.Redis)
				}
			}
		}
		if !found {
			t.Errorf("%v %s has no row", c.view, c.key)
		}
	}
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane} {
		if a, ok := keymap.Match(v, keymap.Ctx{ReadOnly: true}, "y"); !ok || a != keymap.CopyKey {
			t.Errorf("%v y = %v, %v: copying is not a write", v, a, ok)
		}
	}
	if a, ok := keymap.Match(keymap.ValuePane, keymap.Ctx{}, "d"); ok {
		t.Errorf("d in the value pane = %v", a)
	}
}

// The confirm dialog's table: y confirms; n, Enter and Esc cancel (EDIT-1).
func TestEDIT1_ConfirmViewKeys(t *testing.T) {
	for key, want := range map[string]keymap.Action{"y": keymap.ConfirmYes, "n": keymap.ConfirmNo, "enter": keymap.ConfirmNo, "esc": keymap.ConfirmNo} {
		if a, ok := keymap.Match(keymap.Confirm, keymap.Ctx{}, key); !ok || a != want {
			t.Errorf("%s = %v, %v", key, a, ok)
		}
	}
	for _, key := range []string{"Y", "j", "d", "q"} {
		if _, ok := keymap.Match(keymap.Confirm, keymap.Ctx{}, key); ok {
			t.Errorf("%s matches in the confirm view", key)
		}
	}
	if got := keymap.FooterLine(keymap.Confirm, keymap.Ctx{}); got != "y confirm   n / Esc cancel" {
		t.Errorf("footer = %q", got)
	}
}

// e a d in the value pane apply to the open type, and are writes (EDIT-3, 4, 5,
// READ-1); the editor's footer comes from its table (EDIT-9).
func TestEDIT3_ElementKeysDependOnTheOpenType(t *testing.T) {
	for _, c := range []struct {
		typ  string
		key  string
		want keymap.Action
		ok   bool
	}{
		{"string", "e", keymap.EditValue, true}, {"string", "a", 0, false}, {"string", "d", 0, false},
		{"hash", "e", keymap.EditValue, true}, {"hash", "a", keymap.AddElem, true}, {"hash", "d", keymap.DeleteElem, true},
		{"list", "e", keymap.EditValue, true}, {"list", "a", keymap.AddElem, true}, {"list", "d", keymap.DeleteElem, true},
		{"set", "e", keymap.EditValue, true}, {"set", "a", keymap.AddElem, true}, {"set", "d", keymap.DeleteElem, true},
		{"zset", "e", keymap.EditValue, true}, {"zset", "a", keymap.AddElem, true}, {"zset", "d", keymap.DeleteElem, true},
		{"stream", "e", 0, false}, {"stream", "a", 0, false}, {"stream", "d", 0, false},
		{"", "e", 0, false},
	} {
		a, ok := keymap.Match(keymap.ValuePane, keymap.Ctx{ValueType: c.typ}, c.key)
		if ok != c.ok || ok && a != c.want {
			t.Errorf("%q %s = %v, %v", c.typ, c.key, a, ok)
		}
		if a, ok := keymap.Match(keymap.ValuePane, keymap.Ctx{ValueType: c.typ, ReadOnly: true}, c.key); ok && a != keymap.ReadOnlyBlocked {
			t.Errorf("%q %s in read-only mode = %v; want the real action gone (ReadOnlyBlocked at most)", c.typ, c.key, a)
		} else if c.ok && !ok {
			t.Errorf("%q %s: a write key of this type must flash (ReadOnlyBlocked) in read-only mode", c.typ, c.key)
		}
	}
	for _, r := range keymap.For(keymap.ValuePane, keymap.Ctx{ValueType: "hash"}) {
		if (r.Action == keymap.EditValue || r.Action == keymap.AddElem || r.Action == keymap.DeleteElem) && !r.Write {
			t.Errorf("%s is not marked Write", r.Key)
		}
	}
}

func TestEDIT9_EditorViewKeysAndFooter(t *testing.T) {
	for key, want := range map[string]keymap.Action{"ctrl+s": keymap.EditSave, "esc": keymap.EditCancel} {
		if a, ok := keymap.Match(keymap.Editor, keymap.Ctx{}, key); !ok || a != want {
			t.Errorf("%s = %v, %v", key, a, ok)
		}
	}
	for _, key := range []string{"y", "j", "enter", "a"} {
		if _, ok := keymap.Match(keymap.Editor, keymap.Ctx{}, key); ok {
			t.Errorf("%s is a command in the editor: it is typing", key)
		}
	}
	if got := keymap.FooterLine(keymap.Editor, keymap.Ctx{}); got != "ctrl-s save   Esc cancel" {
		t.Errorf("footer = %q", got)
	}
}

// o toggles a stream's order: it is in the value pane's table only for a
// stream, and no binding there edits one (VIEW-8).
func TestVIEW8_OnlyAStreamHasTheOrderKeyAndNoEditKeys(t *testing.T) {
	has := func(c keymap.Ctx, key string) bool {
		for _, r := range keymap.For(keymap.ValuePane, c) {
			if r.Key == key {
				return true
			}
		}
		_, routed := keymap.Match(keymap.ValuePane, c, key)
		return routed
	}
	if has(keymap.Ctx{}, "o") {
		t.Error("o is bound outside a stream")
	}
	if !has(keymap.Ctx{ValueType: "stream"}, "o") {
		t.Error("o is not bound in a stream")
	}
	for _, key := range []string{"e", "a"} {
		if has(keymap.Ctx{ValueType: "stream"}, key) {
			t.Errorf("%s is bound in the value pane of a stream", key)
		}
	}
	if has(keymap.Ctx{ValueType: "stream"}, "d") {
		t.Error("d (delete element) is bound in the value pane of a stream; the key itself is deleted from the keys list")
	}
}

// o belongs to streams only, by the type of the open key (the same Ctx.Type
// every type-specific row keys on).
func TestVIEW8_OIsBoundByTheTypeOfTheOpenKey(t *testing.T) {
	for typ, want := range map[string]bool{"stream": true, "list": false, "hash": false, "": false} {
		_, got := keymap.Match(keymap.ValuePane, keymap.Ctx{ValueType: typ}, "o")
		if got != want {
			t.Errorf("o with type %q routes = %v, want %v", typ, got, want)
		}
	}
}

// `a` in the keys list creates a key (EDIT-5); it is a write, and the type
// chooser has its own keys and footer.
func TestEDIT5_AddKeyIsAWriteOfTheKeysListAndTheChooserHasItsOwnTable(t *testing.T) {
	if a, ok := keymap.Match(keymap.KeysList, keymap.Ctx{}, "a"); !ok || a != keymap.AddKey {
		t.Errorf("a in the keys list = %v, %v", a, ok)
	}
	if a, ok := keymap.Match(keymap.KeysList, keymap.Ctx{ReadOnly: true}, "a"); !ok || a != keymap.ReadOnlyBlocked {
		t.Errorf("a in read-only mode = %v, %v; want ReadOnlyBlocked", a, ok)
	}
	for key, want := range map[string]keymap.Action{"j": keymap.ChooseDown, "down": keymap.ChooseDown, "k": keymap.ChooseUp, "up": keymap.ChooseUp, "enter": keymap.ChooseOK, "esc": keymap.ChooseCancel} {
		if a, ok := keymap.Match(keymap.Chooser, keymap.Ctx{}, key); !ok || a != want {
			t.Errorf("%s in the chooser = %v, %v", key, a, ok)
		}
	}
	if got := keymap.FooterLine(keymap.Chooser, keymap.Ctx{}); got != "j/k move   Enter choose   Esc cancel" {
		t.Errorf("footer = %q", got)
	}
}

// Every element action a type has is one row in the value pane for that type,
// so the help names it ("edit score" on a sorted set); a type that lacks it
// has none.
func TestEDIT3_EachTypeHasOneRowPerElementAction(t *testing.T) {
	for _, typ := range []string{"string", "hash", "list", "set", "zset", "stream"} {
		for _, a := range []keymap.Action{keymap.EditValue, keymap.AddElem, keymap.DeleteElem} {
			n := 0
			for _, r := range keymap.For(keymap.ValuePane, keymap.Ctx{ValueType: typ}) {
				if r.Action == a {
					n++
				}
			}
			if want := slices.Contains(keymap.ElemActions(typ), a); (n == 1) != want || n > 1 {
				t.Errorf("%s: action %v has %d rows, the type has it: %v", typ, a, n, want)
			}
		}
	}
}

func rowFor(t *testing.T, v keymap.View, c keymap.Ctx, label string) keymap.Row {
	t.Helper()
	for _, r := range keymap.For(v, c) {
		if r.Label == label {
			return r
		}
	}
	t.Fatalf("no %q row in %v under %+v", label, v, c)
	return keymap.Row{}
}

// CAP-1: the shortcut rows carry the capability of their command. A row with
// several commands is unavailable when ANY of those it needs is (a set's `e` is
// SREM and SADD), and a row that works on several types (`a`) only when ALL of
// them are.
func TestCAP1_RowsAreUnavailableWhenTheirCommandIsRefused(t *testing.T) {
	list := func(caps ...string) keymap.Ctx {
		c := keymap.Ctx{Caps: map[string]string{}}
		for _, k := range caps {
			c.Caps[k] = "NOPERM " + k
		}
		return c
	}
	for _, tc := range []struct {
		label string
		caps  []string
		want  bool // unavailable
	}{
		{"delete key", []string{"unlink"}, true},
		{"delete key", []string{"expire", "persist"}, false},
		{"set TTL", []string{"expire"}, true},
		{"remove the TTL", []string{"persist"}, true},
		{"rename key", []string{"renamenx"}, true},
		{"rename key", []string{"rename"}, false}, // RENAME is only the overwrite step
		{"add key", []string{"set"}, false},
		{"add key", []string{"set", "hset", "rpush", "sadd"}, false},
		{"add key", []string{"set", "hset", "rpush", "sadd", "zadd"}, true},
		{"copy the key name", []string{"unlink", "expire", "persist", "renamenx"}, false},
	} {
		got := rowFor(t, keymap.KeysList, list(tc.caps...), tc.label).Unavailable != ""
		if got != tc.want {
			t.Errorf("%s with %v refused: unavailable = %v, want %v", tc.label, tc.caps, got, tc.want)
		}
	}
	for _, tc := range []struct {
		typ, label string
		caps       []string
		want       bool
	}{
		{"string", "edit value", []string{"set"}, true},
		{"hash", "edit value", []string{"hset"}, true},
		{"hash", "add field", []string{"hset"}, true},
		{"hash", "delete field", []string{"hset"}, false},
		{"hash", "delete field", []string{"hdel"}, true},
		{"list", "edit item", []string{"lset"}, true},
		{"list", "add item", []string{"rpush"}, true},
		{"list", "delete item", []string{"lset"}, true},
		{"list", "delete item", []string{"lrem"}, true},
		{"list", "delete item", []string{"rpush"}, false},
		{"set", "edit member", []string{"sadd"}, true},
		{"set", "edit member", []string{"srem"}, true},
		{"set", "add member", []string{"sadd"}, true},
		{"set", "delete member", []string{"srem"}, true},
		{"set", "delete member", []string{"sadd"}, false},
		{"zset", "edit score", []string{"zadd"}, true},
		{"zset", "add member", []string{"zadd"}, true},
		{"zset", "delete member", []string{"zrem"}, true},
	} {
		c := list(tc.caps...)
		c.ValueType = tc.typ
		got := rowFor(t, keymap.ValuePane, c, tc.label).Unavailable != ""
		if got != tc.want {
			t.Errorf("%s %s with %v refused: unavailable = %v, want %v", tc.typ, tc.label, tc.caps, got, tc.want)
		}
	}
}

// CAP-4: a key whose row is unavailable does not route, and Blocked finds it so
// the app can say why; a key that is simply not valid here is not blocked.
func TestCAP4_BlockedFindsTheKeyOfAnUnavailableRow(t *testing.T) {
	c := keymap.Ctx{Caps: map[string]string{"unlink": "NOPERM no unlink"}}
	if _, ok := keymap.Match(keymap.KeysList, c, "d"); ok {
		t.Error("an unavailable key routes")
	}
	b, why, ok := keymap.Blocked(keymap.KeysList, c, "d")
	if !ok || why != "NOPERM no unlink" || b.Cap != "unlink" || b.Key != "d" {
		t.Errorf("Blocked = %+v, %q, %v", b, why, ok)
	}
	for _, key := range []string{"t", "j", "ctrl+c", "?"} {
		if _, _, ok := keymap.Blocked(keymap.KeysList, c, key); ok {
			t.Errorf("%s is not blocked", key)
		}
	}
	if _, _, ok := keymap.Blocked(keymap.KeysList, keymap.Ctx{}, "d"); ok {
		t.Error("nothing is blocked when nothing is refused")
	}
}

// `t` sends EXPIRE, or PERSIST for an empty answer: it needs both.
func TestCAP1_SetTTLNeedsExpireAndPersist(t *testing.T) {
	for _, f := range []caps.Feature{caps.Expire, caps.Persist} {
		c := keymap.Ctx{Caps: map[string]string{string(f): "refused"}}
		if rowFor(t, keymap.KeysList, c, "set TTL").Unavailable == "" {
			t.Errorf("t is available with %s refused", f)
		}
	}
}

// The README shortcut table (ticket 23) is copied from this package and the
// in-app ? help is generated from keymap at runtime, so the facts the README
// states are pinned here against For(...): ctrl-r is a keys-list key only,
// the global rows are appended only for the keys list and value pane (the
// raw pane has its own `:` row), L closes the log from inside it, and the
// type chooser has no g/G jump.
func TestHELP2_ReadmeShortcutFactsArePinnedInKeymap(t *testing.T) {
	// A context that shows the most rows, so an absence in it is meaningful.
	ctx := keymap.Ctx{Filter: true, ValueType: "hash"}
	views := []keymap.View{
		keymap.KeysList, keymap.ValuePane, keymap.Log, keymap.Confirm,
		keymap.Editor, keymap.RawPane, keymap.Chooser, keymap.TypeBack,
		keymap.LargeRead,
	}
	hasRow := func(v keymap.View, key string) bool {
		for _, r := range keymap.For(v, ctx) {
			if r.Key == key {
				return true
			}
		}
		return false
	}
	hasActionKey := func(v keymap.View, key string, a keymap.Action) bool {
		for _, r := range keymap.For(v, ctx) {
			if slices.Contains(r.Keys, key) && r.Action == a {
				return true
			}
		}
		return false
	}

	// (a) ctrl-r exists only in the keys list: no value-pane row.
	for _, v := range views {
		want := v == keymap.KeysList
		if got := hasRow(v, "ctrl-r"); got != want {
			t.Errorf("%v: ctrl-r row present = %v, want %v", v, got, want)
		}
		if a, ok := keymap.Match(v, ctx, "ctrl+r"); ok != want || want && a != keymap.Refresh {
			t.Errorf("%v: Match(ctrl+r) = %v, %v; want Refresh, %v", v, a, ok, want)
		}
	}

	// (b) The global rows are appended only for the keys list and the value
	// pane. The raw pane's `:` is its own row ("next raw command"), pinned by
	// the RawPane exception; ctrl-c's row appears there too, but its routing
	// is hard-wired in the root model, so Match never sees it.
	for _, v := range views {
		isMain := v == keymap.KeysList || v == keymap.ValuePane
		for _, k := range []string{":", ":db <n>", "L", "?", ":q", "ctrl-c"} {
			want := isMain || (v == keymap.RawPane && k == ":")
			if got := hasRow(v, k); got != want {
				t.Errorf("%v: global row %q present = %v, want %v", v, k, got, want)
			}
		}
		if got := hasActionKey(v, "L", keymap.ShowLog); got != isMain {
			t.Errorf("%v: L opens the log = %v, want %v", v, got, isMain)
		}
	}

	// (c) In the log view, L is the close action (its Esc row carries L).
	if !hasActionKey(keymap.Log, "L", keymap.CloseLog) {
		t.Error("the log view has no L binding with the CloseLog action")
	}
	if a, ok := keymap.Match(keymap.Log, ctx, "L"); !ok || a != keymap.CloseLog {
		t.Errorf("Match(Log, L) = %v, %v; want CloseLog, true", a, ok)
	}

	// (d) The type chooser moves with j/k only: no g/G binding. The log has
	// g/G, so the chooser's absence is a real distinction, not a vacuity.
	if hasRow(keymap.Chooser, "g/G") {
		t.Error("the chooser has a g/G row")
	}
	for _, k := range []string{"g", "G"} {
		if _, ok := keymap.Match(keymap.Chooser, ctx, k); ok {
			t.Errorf("chooser Match(%q) routes", k)
		}
		for _, b := range keymap.Routes(keymap.Chooser, ctx) {
			if slices.Contains(b.Keys, k) {
				t.Errorf("chooser routes %q (%q)", k, b.Key)
			}
		}
	}
	if a, ok := keymap.Match(keymap.Log, ctx, "g"); !ok || a != keymap.Top {
		t.Errorf("Match(Log, g) = %v, %v; want Top, true", a, ok)
	}
}

// S5: every capability a binding names is a feature the registry knows, so a
// typo cannot make a row permanently available.
func TestCAP1_EveryBindingCapIsAKnownFeature(t *testing.T) {
	known := map[caps.Feature]bool{}
	for _, f := range caps.All() {
		known[f] = true
	}
	for _, v := range []keymap.View{keymap.KeysList, keymap.ValuePane, keymap.Log, keymap.Confirm, keymap.Editor, keymap.RawPane, keymap.Chooser} {
		for _, typ := range []string{"", "string", "hash", "list", "set", "zset", "stream"} {
			for _, r := range keymap.For(v, keymap.Ctx{ValueType: typ, Filter: true}) {
				for _, f := range append(append([]caps.Feature{r.Cap}, r.Need...), r.OneOf...) {
					if f != "" && !known[f] {
						t.Errorf("%v %q: unknown capability %q", v, r.Label, f)
					}
				}
			}
		}
	}
}
