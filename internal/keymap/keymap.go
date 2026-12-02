// Package keymap is the one table of shortcuts. The hint bar and the help
// modal are both generated from it (HELP-2), so they cannot disagree. A later
// ticket adds a shortcut by adding one Binding line to a table here.
package keymap

import "strings"

// View is a screen the user can be in; each has its own table.
type View int

const (
	KeysList View = iota
	ValuePane
)

func (v View) String() string {
	if v == ValuePane {
		return "value"
	}
	return "keys list"
}

// Ctx is the mode a binding may depend on (HELP-3). Read-only mode joins it
// with the write tickets.
type Ctx struct {
	Filter bool // a filter is active on the keys list
}

// Binding is one shortcut.
type Binding struct {
	Key   string         // as shown: "j/k", "Enter", ":db <n>"
	Label string         // what it does, in the help modal
	Redis string         // the Redis command(s) it sends, "none" if it sends nothing
	Hint  string         // short label for the hint bar; empty: not shown there
	Write bool           // changes data; hidden in read-only mode (data only for now)
	Cap   string         // capability the server must have, empty for none (data only for now)
	When  func(Ctx) bool // nil: always valid in its view
}

func (b Binding) valid(c Ctx) bool { return b.When == nil || b.When(c) }

func filterActive(c Ctx) bool { return c.Filter }

// keysList is the keys list view's table, in hint-bar order.
var keysList = []Binding{
	{Key: "j/k", Label: "move selection", Redis: "none", Hint: "move"},
	{Key: "g/G", Label: "jump to top / bottom", Redis: "none"},
	{Key: "Enter", Label: "open key", Redis: "none yet", Hint: "open"},
	{Key: "/", Label: "filter keys", Redis: "SCAN 0 MATCH <pattern> COUNT 200", Hint: "filter"},
	{Key: "Esc", Label: "clear the filter", Redis: "SCAN 0 COUNT 200", Hint: "clear filter", When: filterActive},
	{Key: "m", Label: "load more", Redis: "SCAN <cursor> …"},
	{Key: "ctrl-r", Label: "refresh", Redis: "SCAN 0 …"},
}

// valuePane is the value view's table.
var valuePane = []Binding{
	{Key: "Esc", Label: "back to the keys list", Redis: "none", Hint: "back"},
}

// global entries are valid in every view and come after the view's own.
var global = []Binding{
	{Key: ":", Label: "raw command", Redis: "the command you type", Hint: "command"},
	{Key: ":db <n>", Label: "switch database", Redis: "SELECT n"},
	{Key: "?", Label: "help", Redis: "none", Hint: "help"},
	{Key: ":q", Label: "quit", Redis: "none", Hint: "quit"},
	{Key: "ctrl-c", Label: "quit", Redis: "none"},
}

// For is every binding valid in view v under c: what the help modal lists.
func For(v View, c Ctx) []Binding {
	own := keysList
	if v == ValuePane {
		own = valuePane
	}
	var out []Binding
	for _, b := range append(append([]Binding(nil), own...), global...) {
		if b.valid(c) {
			out = append(out, b)
		}
	}
	return out
}

// HintBindings is the subset of For that the hint bar shows.
func HintBindings(v View, c Ctx) []Binding {
	var out []Binding
	for _, b := range For(v, c) {
		if b.Hint != "" {
			out = append(out, b)
		}
	}
	return out
}

// HintLine is the hint bar text: "key label" pairs, two spaces apart.
func HintLine(v View, c Ctx) string {
	var parts []string
	for _, b := range HintBindings(v, c) {
		parts = append(parts, b.Key+" "+b.Hint)
	}
	return strings.Join(parts, "  ")
}
