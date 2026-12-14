package keymap

// The confirm dialog (EDIT-1) is an overlay with its own table; its View and
// Actions are declared in keymap.go with the others. Default is No: Enter
// cancels, and any key not listed does nothing.
var confirmTable = []Binding{
	{Key: "y", Label: "send the command", Redis: "the command shown", Hint: "confirm", Keys: []string{"y"}, Action: ConfirmYes, Write: true},
	{Key: "n / Esc", Label: "cancel", Redis: "none", Hint: "cancel", Keys: []string{"n", "esc", "enter"}, Action: ConfirmNo, When: func(c Ctx) bool { return !c.BackToEditor }},
	{Key: "n / Esc", Label: "back to the editor", Redis: "none", Hint: "back to editor", Keys: []string{"n", "esc", "enter"}, Action: ConfirmNo, When: func(c Ctx) bool { return c.BackToEditor }},
}
