package keymap

// The two dialogs of the guarded raw commands (RAW-5). The type-back dialog
// reads typed text itself; its table is the footer and the help rows. Enter
// there confirms only when the text is right, which the dialog decides.
var typeBackTable = []Binding{
	{Key: "Enter", Label: "run the command if the text matches", Redis: "the command shown", Hint: "confirm", Keys: []string{"enter"}, Action: ConfirmYes},
	{Key: "Esc", Label: "cancel", Redis: "none", Hint: "cancel", Keys: []string{"esc"}, Action: ConfirmNo},
}

// The large-read dialog offers the paged view in place of the read: y and
// Enter open it, n and Esc cancel.
var largeReadTable = []Binding{
	{Key: "y / Enter", Label: "open the key in the paged view", Redis: "the paged readers", Hint: "open", Keys: []string{"y", "enter"}, Action: ConfirmYes},
	{Key: "n / Esc", Label: "cancel", Redis: "none", Hint: "cancel", Keys: []string{"n", "esc"}, Action: ConfirmNo},
}
