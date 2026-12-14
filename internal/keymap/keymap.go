// Package keymap is the one table of shortcuts. It drives three things from
// the same rows: routing (Match turns a key press into an Action), the hint
// bar and the help modal (HELP-2). A row cannot exist without working routing,
// and a key cannot work without a row; the one exception is ctrl-c, which the
// root model handles before anything else (HardWired) so it always quits.
// A later ticket adds a shortcut with one Binding line and one case for its
// Action in the root model.
package keymap

import (
	"slices"
	"strings"

	"github.com/VictorArsjad/tardis/internal/caps"
)

// View is a screen the user can be in; each has its own table.
type View int

const (
	KeysList View = iota
	ValuePane
	// Log is the command log's view: only its own table applies in it.
	Log
	// Confirm is the confirm dialog's view (EDIT-1): only its own table applies.
	Confirm
	// Editor is the text editor overlay's view (EDIT-9): its own table, for the
	// keys that are not typing.
	Editor
	// RawPane is the raw command reply pane's view (raw.go has its table).
	RawPane
	// Chooser is the new-key wizard's type chooser (chooser.go has its table).
	Chooser
	// TypeBack is the type-the-name dialog of FLUSHDB and FLUSHALL (RAW-5).
	TypeBack
	// LargeRead is the dialog that offers the paged view for a raw read of a big value (RAW-5).
	LargeRead
)

func (v View) String() string {
	switch v {
	case ValuePane:
		return "value"
	case Log:
		return "command log"
	case Confirm:
		return "confirm"
	case Editor:
		return "editor"
	case RawPane:
		return "raw command"
	case Chooser:
		return "type chooser"
	case TypeBack:
		return "confirm flush"
	case LargeRead:
		return "large value"
	}
	return "keys list"
}

// Action is what a key press asks for. The root model switches on it; the
// views receive actions, never raw key names.
type Action int

const (
	None Action = iota
	MoveDown
	MoveUp
	Top
	Bottom
	Open
	Filter
	ClearFilter
	LoadMore
	Refresh
	Back
	Command // open the `:` prompt
	Help
	// The value pane's own actions: its keys scroll the value, not the list.
	ScrollDown
	ScrollUp
	ScrollTop
	ScrollBottom
	CycleFormat // f: text → json → hex, a view only
	ValueMore   // m: the next window of a large value
	ToggleOrder // o: a stream, oldest or newest first
	// The command log's actions (log.go has its table).
	ShowLog // open the command log (global)
	ToggleAuto
	Copy
	CloseLog
	// The key actions of ticket 15, in the keys list and (but Delete) the value pane.
	Delete  // d: UNLINK the selected key
	SetTTL  // t: prompt for seconds, EXPIRE or PERSIST
	Persist // p: PERSIST
	Rename  // r: prompt for the new name, RENAMENX
	CopyKey // y: copy the key name
	// ReadOnlyBlocked is a write key pressed in read-only mode (READ-1): the
	// root model flashes "read-only mode" and sends nothing. Precedence:
	// read-only wins over capabilities — in read-only mode this is always the
	// answer for a write key, even when a capability it needs is also
	// missing; caps never pre-empt the mode.
	ReadOnlyBlocked
	// The confirm dialog's actions (confirm.go in package app has its table).
	ConfirmYes
	ConfirmNo
	// The element edits of ticket 16 in the value pane, and the editor's own keys.
	EditValue  // e: edit the string, or the selected hash field's value
	AddElem    // a: add a hash field
	DeleteElem // d: delete the selected hash field
	EditSave   // ctrl-s in the editor
	EditCancel // Esc in the editor
	// The raw command pane's own actions (raw.go has its table).
	PageDown
	PageUp
	CloseRaw
	// Ticket 17: `a` in the keys list creates a key, and the type chooser's keys.
	AddKey
	ChooseDown
	ChooseUp
	ChooseOK
	ChooseCancel
	// ToggleMinimal is z: switch between minimal and full mode (MIN-7). It
	// only redraws (MIN-8); the root model decides the new mode.
	ToggleMinimal
)

// Ctx is the mode and the session facts a binding may depend on (HELP-3).
type Ctx struct {
	Filter   bool // a filter is active on the keys list
	ReadOnly bool // read-only mode: write bindings are hidden (READ-1)
	HideAuto bool // the command log hides auto commands (CMD-3)
	// Minimal is minimal (zen) mode: z's row names the mode it switches to
	// (MIN-7), as the log's `a` names hiding or showing.
	Minimal bool
	// ValueType is the type of the key open in the value pane ("" in the keys
	// list and until it is read): the element edits apply to some types only.
	ValueType string
	// BackToEditor is for the confirm dialog opened from the editor: n and Esc
	// go back to the text, they do not just cancel.
	BackToEditor bool
	// Caps maps a capability the server lacks to the reason (CAP-1): bindings
	// that need it are left off the hint bar and marked unavailable in help (CAP-4).
	Caps map[string]string
}

// Binding is one shortcut.
type Binding struct {
	Key   string // as shown: "j/k", "Enter", ":db <n>"
	Label string // what it does, in the help modal
	Redis string // the Redis command(s) it sends, "none" if it sends nothing
	Hint  string // short label for the hint bar; empty: not shown there
	// HintLow rows are the first to leave a hint bar that is too short, so the
	// write keys never push ":" and ":q quit" off it.
	HintLow bool
	Keys    []string // key names that trigger Action (tea.KeyPressMsg.String)
	// Action is what Keys trigger. Command is, for a `:` command, its usage
	// ("db <n>", "q"): it is routed by the `:` prompt, not by Match.
	Action  Action
	Command string
	// Unlisted rows route keys but are not shown: the second half of a row
	// such as j/k, which lists once.
	Unlisted bool
	// HardWired rows are shown but handled by the root model before routing.
	HardWired bool
	Write     bool // changes data; hidden in read-only mode
	// Cap is the capability (a caps.Feature) the server must have, empty for
	// none: the row is unavailable when the server refused its command (CAP-1).
	// Need lists further capabilities the key needs as well (every one is
	// required), OneOf alternatives of which one is enough (`a` creates a key
	// of any type: it is unavailable only when every type's command is).
	Cap   caps.Feature
	Need  []caps.Feature
	OneOf []caps.Feature
	When  func(Ctx) bool // nil: always valid in its view
}

// Row is a binding as the help modal and hint bar show it.
type Row struct {
	Binding
	Unavailable string // reason the binding cannot be used here; empty if it can
}

// RedisText is the help modal's Redis column: the command, or why the
// binding is unavailable (CAP-4).
func (r Row) RedisText() string {
	if r.Unavailable != "" {
		return "unavailable here: " + r.Unavailable
	}
	return r.Redis
}

func filterActive(c Ctx) bool { return c.Filter }

func toMinimal(c Ctx) bool { return !c.Minimal }
func toFull(c Ctx) bool    { return c.Minimal }

// elemActions is which element actions the value pane offers per key type
// (tickets 16 and 17). The app has one handler table with the same keys
// (elemTable in package app); a test holds the two together. A type that is
// not here has no element edits: its e, a and d rows are hidden.
var elemActions = map[string][]Action{
	"string": {EditValue},
	"hash":   {EditValue, AddElem, DeleteElem},
	"list":   {EditValue, AddElem, DeleteElem},
	"set":    {EditValue, AddElem, DeleteElem},
	"zset":   {EditValue, AddElem, DeleteElem},
}

// ElemTypes is the key types that have element edits.
func ElemTypes() []string {
	var out []string
	for t := range elemActions {
		out = append(out, t)
	}
	slices.Sort(out)
	return out
}

// ElemActions is the element actions the value pane offers for key type typ.
func ElemActions(typ string) []Action { return slices.Clone(elemActions[typ]) }

// onType is the validity of an element action's row: the open key is of type
// typ and that type has the action. Each type has its own rows, so the help
// names what the key does there ("edit score" on a sorted set); a test holds
// the rows and elemActions together.
func onType(typ string, a Action) func(Ctx) bool {
	return func(c Ctx) bool { return c.ValueType == typ && slices.Contains(elemActions[typ], a) }
}

func onStream(c Ctx) bool { return c.ValueType == "stream" }

// keysList is the keys list view's table, in hint-bar order.
var keysList = []Binding{
	{Key: "j/k", Label: "move selection", Redis: "none", Hint: "move", Keys: []string{"j", "down"}, Action: MoveDown},
	{Key: "j/k", Label: "move selection", Redis: "none", Keys: []string{"k", "up"}, Action: MoveUp, Unlisted: true},
	{Key: "g/G", Label: "jump to top / bottom", Redis: "none", Keys: []string{"g"}, Action: Top},
	{Key: "g/G", Label: "jump to top / bottom", Redis: "none", Keys: []string{"G"}, Action: Bottom, Unlisted: true},
	{Key: "Enter", Label: "open key", Redis: "TYPE, TTL, STRLEN, GETRANGE", Hint: "open", Keys: []string{"enter"}, Action: Open},
	{Key: "/", Label: "filter keys", Redis: "SCAN 0 MATCH <pattern> COUNT 200", Hint: "filter", Keys: []string{"/"}, Action: Filter},
	{Key: "Esc", Label: "clear the filter", Redis: "SCAN 0 COUNT 200", Hint: "clear filter", Keys: []string{"esc"}, Action: ClearFilter, When: filterActive},
	{Key: "m", Label: "load more", Redis: "SCAN <cursor> …", Keys: []string{"m"}, Action: LoadMore},
	{Key: "ctrl-r", Label: "refresh", Redis: "SCAN 0 …", Keys: []string{"ctrl+r"}, Action: Refresh},
	{Key: "a", Label: "add key", Redis: "SET NX, HSET, RPUSH, SADD, ZADD", Hint: "add", HintLow: true, Keys: []string{"a"}, Action: AddKey, Write: true, OneOf: []caps.Feature{caps.Set, caps.HSet, caps.RPush, caps.SAdd, caps.ZAdd}},
	{Key: "d", Label: "delete key", Redis: "UNLINK key", Hint: "delete", HintLow: true, Keys: []string{"d"}, Action: Delete, Write: true, Cap: caps.Unlink},
	keyTTL, keyPersist, keyRename, keyCopy, keyMinimal, keyFull,
}

// The key actions shared by the keys list and the value pane: they act on the
// selected key and on the open one.
var (
	keyTTL     = Binding{Key: "t", Label: "set TTL", Redis: "EXPIRE key n / PERSIST key", Hint: "ttl", HintLow: true, Keys: []string{"t"}, Action: SetTTL, Write: true, Cap: caps.Expire, Need: []caps.Feature{caps.Persist}}
	keyPersist = Binding{Key: "p", Label: "remove the TTL", Redis: "PERSIST key", Hint: "persist", HintLow: true, Keys: []string{"p"}, Action: Persist, Write: true, Cap: caps.Persist}
	keyRename  = Binding{Key: "r", Label: "rename key", Redis: "RENAMENX old new / RENAME", Hint: "rename", HintLow: true, Keys: []string{"r"}, Action: Rename, Write: true, Cap: caps.RenameNX}
	keyCopy    = Binding{Key: "y", Label: "copy the key name", Redis: "none", Hint: "copy", HintLow: true, Keys: []string{"y"}, Action: CopyKey}
	// z is two rows, one valid at a time (like the log's `a`), so help says
	// what the key will do now (MIN-7, MIN-9).
	keyMinimal = Binding{Key: "z", Label: "minimal mode", Redis: "none", Hint: "minimal", HintLow: true, Keys: []string{"z"}, Action: ToggleMinimal, When: toMinimal}
	keyFull    = Binding{Key: "z", Label: "full mode", Redis: "none", Hint: "full", HintLow: true, Keys: []string{"z"}, Action: ToggleMinimal, When: toFull}
)

// valuePane is the value view's table.
var valuePane = []Binding{
	{Key: "j/k", Label: "scroll", Redis: "none", Hint: "scroll", Keys: []string{"j", "down"}, Action: ScrollDown},
	{Key: "j/k", Label: "scroll", Redis: "none", Keys: []string{"k", "up"}, Action: ScrollUp, Unlisted: true},
	{Key: "g/G", Label: "jump to top / bottom", Redis: "none", Keys: []string{"g"}, Action: ScrollTop},
	{Key: "g/G", Label: "jump to top / bottom", Redis: "none", Keys: []string{"G"}, Action: ScrollBottom, Unlisted: true},
	{Key: "f", Label: "cycle format (text, json, hex)", Redis: "none", Hint: "format", Keys: []string{"f"}, Action: CycleFormat},
	{Key: "m", Label: "load more", Redis: "GETRANGE key <start> <end> / HSCAN|SSCAN key <cursor> COUNT 1000 / LRANGE|ZRANGE key <start> <end> / XRANGE|XREVRANGE key <id> + COUNT 100", Hint: "more", Keys: []string{"m"}, Action: ValueMore},
	{Key: "o", Label: "toggle order (oldest / newest first)", Redis: "XRANGE key - + COUNT 100 / XREVRANGE key + - COUNT 100", Hint: "order", Keys: []string{"o"}, Action: ToggleOrder, When: onStream},
	elem("string", "e", EditValue, "edit value", "SET key value KEEPTTL", caps.Set),
	elem("hash", "e", EditValue, "edit value", "HSET key field value", caps.HSet),
	elem("list", "e", EditValue, "edit item", "LSET key index value", caps.LSet),
	elem("set", "e", EditValue, "edit member", "SREM key old + SADD key new (MULTI)", caps.SRem, caps.SAdd),
	elem("zset", "e", EditValue, "edit score", "ZADD key XX score member", caps.ZAdd),
	elem("hash", "a", AddElem, "add field", "HSET key field value", caps.HSet),
	elem("list", "a", AddElem, "add item", "RPUSH key value", caps.RPush),
	elem("set", "a", AddElem, "add member", "SADD key member", caps.SAdd),
	elem("zset", "a", AddElem, "add member", "ZADD key score member", caps.ZAdd),
	elem("hash", "d", DeleteElem, "delete field", "HDEL key field", caps.HDel),
	elem("list", "d", DeleteElem, "delete item", "LSET key index tombstone, LREM key 1 tombstone", caps.LSet, caps.LRem),
	elem("set", "d", DeleteElem, "delete member", "SREM key member", caps.SRem),
	elem("zset", "d", DeleteElem, "delete member", "ZREM key member", caps.ZRem),
	keyTTL, keyPersist, keyRename, keyCopy, keyMinimal, keyFull,
	{Key: "Esc", Label: "back to the keys list", Redis: "none", Hint: "back", Keys: []string{"esc"}, Action: Back},
}

// elem is the row of element action a (key key) for key type typ: each type
// has its own, so the help says what the key does there ("edit score" on a
// sorted set). The hint is the action's, the same for every type.
//
// feats are the capabilities its command(s) need: the first is the binding's
// Cap, the rest its Need (a set's `e` sends SREM and SADD, both required).
func elem(typ, key string, a Action, label, redis string, feats ...caps.Feature) Binding {
	hint := map[Action]string{EditValue: "edit", AddElem: "add", DeleteElem: "delete"}[a]
	return Binding{Key: key, Label: label, Redis: redis, Hint: hint, HintLow: true, Keys: []string{key}, Action: a, Write: true, When: onType(typ, a), Cap: feats[0], Need: feats[1:]}
}

// global entries are valid in every view and come after the view's own.
var global = []Binding{
	{Key: ":", Label: "raw command", Redis: "the command you type", Hint: "command", Keys: []string{":"}, Action: Command},
	{Key: ":db <n>", Label: "switch database", Redis: "SELECT n", Command: "db <n>"},
	{Key: "L", Label: "command log", Redis: "none", Keys: []string{"L"}, Action: ShowLog},
	{Key: "?", Label: "help", Redis: "none", Hint: "help", Keys: []string{"?"}, Action: Help},
	{Key: ":q", Label: "quit", Redis: "none", Hint: "quit", Command: "q"},
	{Key: "ctrl-c", Label: "quit", Redis: "none", Keys: []string{"ctrl+c"}, HardWired: true},
}

func table(v View) []Binding {
	switch v {
	case Log:
		return logTable
	case Confirm:
		return confirmTable
	case Editor:
		return editorTable
	case Chooser:
		return chooserTable
	case TypeBack:
		return typeBackTable
	case LargeRead:
		return largeReadTable
	}
	if v == RawPane {
		return rawTable
	}
	own := keysList
	if v == ValuePane {
		own = valuePane
	}
	return append(append([]Binding(nil), own...), global...)
}

// readOnlyBlocked reports whether b is a write binding that read-only mode
// hides (READ-1): the one predicate state and Match share, so they cannot
// drift. Precedence: read-only wins over capabilities — a write binding is
// blocked by the mode whether or not a capability it needs is also missing;
// missing only decides availability outside read-only mode.
func (b Binding) readOnlyBlocked(c Ctx) bool {
	return c.ReadOnly && b.Write && (b.When == nil || b.When(c))
}

// state reports whether b is usable under c: hidden (write key in read-only
// mode, or When is false), or unavailable with a reason.
func (b Binding) state(c Ctx) (shown bool, unavailable string) {
	if b.When != nil && !b.When(c) {
		return false, ""
	}
	if b.readOnlyBlocked(c) {
		return false, ""
	}
	return true, b.missing(c)
}

// missing is why the server cannot serve b: the reason of the first required
// capability it refused, or, when it has alternatives, of the first one if all
// are refused. Empty when the binding works.
func (b Binding) missing(c Ctx) string {
	if why := c.Caps[string(b.Cap)]; why != "" {
		return why
	}
	for _, n := range b.Need {
		if why := c.Caps[string(n)]; why != "" {
			return why
		}
	}
	first := ""
	for _, o := range b.OneOf {
		why := c.Caps[string(o)]
		if why == "" {
			return ""
		}
		if first == "" {
			first = why
		}
	}
	return first
}

func rowsOf(tbl []Binding, c Ctx) []Row {
	var out []Row
	for _, b := range tbl {
		if shown, why := b.state(c); shown && !b.Unlisted {
			out = append(out, Row{b, why})
		}
	}
	return out
}

func matchIn(tbl []Binding, c Ctx, key string) (Action, bool) {
	for _, b := range tbl {
		shown, why := b.state(c)
		if !shown || why != "" || b.HardWired {
			continue
		}
		for _, k := range b.Keys {
			if k == key {
				return b.Action, true
			}
		}
	}
	// A write key of this view pressed in read-only mode (READ-1). Read-only
	// wins over capabilities (see readOnlyBlocked): always ReadOnlyBlocked.
	for _, b := range tbl {
		if b.HardWired || !b.readOnlyBlocked(c) {
			continue
		}
		for _, k := range b.Keys {
			if k == key {
				return ReadOnlyBlocked, true
			}
		}
	}
	return None, false
}

// For is every row the help modal lists for view v under c: hidden bindings
// are dropped, unavailable ones carry their reason.
func For(v View, c Ctx) []Row { return rowsOf(table(v), c) }

// Routes is every binding that is valid in view v under c, listed or not, and
// not hidden or unavailable: what a test presses to prove each row routes.
func Routes(v View, c Ctx) []Binding {
	var out []Binding
	for _, b := range table(v) {
		if shown, why := b.state(c); shown && why == "" {
			out = append(out, b)
		}
	}
	return out
}

// Match is the action key triggers in view v under c. It applies validity,
// Write (READ-1) and Cap (CAP-1): a key that is hidden or unavailable does
// not match.
func Match(v View, c Ctx, key string) (Action, bool) { return matchIn(table(v), c, key) }

// Blocked is the binding that key would trigger in view v under c if its
// command were not refused by the server, and why it is: the root model flashes
// the reason when such a key is pressed (CAP-4).
func Blocked(v View, c Ctx, key string) (b Binding, why string, ok bool) {
	for _, b := range table(v) {
		shown, why := b.state(c)
		if !shown || why == "" || b.HardWired {
			continue
		}
		if slices.Contains(b.Keys, key) {
			return b, why, true
		}
	}
	return Binding{}, "", false
}

// Commands are the `:` commands tardis reserves, as the prompt completes them:
// the name, with a trailing space when it takes an argument.
func Commands() []string {
	var out []string
	for _, b := range global {
		if b.Command == "" {
			continue
		}
		name, arg, _ := strings.Cut(b.Command, " ")
		if arg != "" {
			name += " "
		}
		out = append(out, name)
	}
	return out
}

// hintRows are the rows the hint bar can show: those with a hint that are
// not unavailable.
func hintRows(rs []Row) []Row {
	var out []Row
	for _, r := range rs {
		if r.Hint != "" && r.Unavailable == "" {
			out = append(out, r)
		}
	}
	return out
}

// HintLine is the hint bar text: "key label" pairs two spaces apart. When it
// does not fit width cells, whole entries are dropped from the end, but "?
// help" always stays. Rows marked HintLow go first. width <= 0 means no limit.
func HintLine(v View, c Ctx, width int) string {
	rows := hintRows(For(v, c))
	join := func(rs []Row) string {
		var parts []string
		for _, r := range rs {
			parts = append(parts, r.Key+" "+r.Hint)
		}
		return strings.Join(parts, "  ")
	}
	for width > 0 && len([]rune(join(rows))) > width { // keys and labels are single-width text
		drop := -1
		for i := len(rows) - 1; i >= 0 && drop < 0; i-- {
			if rows[i].HintLow {
				drop = i
			}
		}
		for i := len(rows) - 1; i >= 0 && drop < 0; i-- {
			if rows[i].Action != Help {
				drop = i
			}
		}
		if drop < 0 {
			return ""
		}
		rows = append(rows[:drop:drop], rows[drop+1:]...)
	}
	return join(rows)
}
