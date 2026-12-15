package keymap

// The editor overlay (EDIT-9) has its own table for the keys that are not
// typing; every other key edits the text. Its footer is built from these rows.
var editorTable = []Binding{
	{Key: "ctrl-s", Label: "save: open the confirm dialog", Redis: "the write shown in the dialog", Hint: "save", Keys: []string{"ctrl+s"}, Action: EditSave, Write: true},
	{Key: "Esc", Label: "cancel", Redis: "none", Hint: "cancel", Keys: []string{"esc"}, Action: EditCancel},
}
