package keymap

// The new-key wizard's type chooser (EDIT-5) is an overlay with its own table.
var chooserTable = []Binding{
	{Key: "j/k", Label: "move the selection", Redis: "none", Hint: "move", Keys: []string{"j", "down"}, Action: ChooseDown},
	{Key: "j/k", Label: "move the selection", Redis: "none", Keys: []string{"k", "up"}, Action: ChooseUp, Unlisted: true},
	{Key: "Enter", Label: "choose the type", Redis: "none", Hint: "choose", Keys: []string{"enter"}, Action: ChooseOK, Write: true},
	{Key: "Esc", Label: "cancel", Redis: "none", Hint: "cancel", Keys: []string{"esc"}, Action: ChooseCancel},
}
