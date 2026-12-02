package keymap

import "strings"

// The command log is an overlay with its own table (CMD-2). Its view and
// actions are declared here, in their own blocks, so that tickets adding to
// the lists in keymap.go do not collide with them.
const (
	// Log is the command log's view: only its own table applies in it.
	Log View = logBase + iota
)

const (
	// ShowLog opens the command log (global).
	ShowLog Action = logBase + iota
	ToggleAuto
	Copy
	CloseLog
)

const logBase = 100

func hideAuto(c Ctx) bool { return !c.HideAuto }
func showAuto(c Ctx) bool { return c.HideAuto }

// logTable is the log view's table, in footer order. `a` is two rows, one
// valid at a time, so the footer says what the key will do now.
var logTable = []Binding{
	{Key: "j/k", Label: "move the selection", Redis: "none", Keys: []string{"j", "down"}, Action: MoveDown},
	{Key: "j/k", Label: "move the selection", Redis: "none", Keys: []string{"k", "up"}, Action: MoveUp, Unlisted: true},
	{Key: "g/G", Label: "jump to the oldest / newest", Redis: "none", Keys: []string{"g"}, Action: Top},
	{Key: "g/G", Label: "jump to the oldest / newest", Redis: "none", Keys: []string{"G"}, Action: Bottom, Unlisted: true},
	{Key: "a", Label: "hide auto commands", Redis: "none", Hint: "hide auto", Keys: []string{"a"}, Action: ToggleAuto, When: hideAuto},
	{Key: "a", Label: "show auto commands", Redis: "none", Hint: "show auto", Keys: []string{"a"}, Action: ToggleAuto, When: showAuto},
	{Key: "y", Label: "copy the selected command", Redis: "none", Hint: "copy command", Keys: []string{"y"}, Action: Copy},
	{Key: "Esc", Label: "close the log (L too)", Redis: "none", Hint: "close", Keys: []string{"esc", "L"}, Action: CloseLog},
}

// FooterLine is an overlay's footer: the hint of every row that has one, three
// spaces apart, as in the help modal's "j/k scroll   Esc close".
func FooterLine(v View, c Ctx) string {
	var parts []string
	for _, r := range hintRows(For(v, c)) {
		parts = append(parts, r.Key+" "+r.Hint)
	}
	return strings.Join(parts, "   ")
}
