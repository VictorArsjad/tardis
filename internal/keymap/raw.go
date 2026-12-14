package keymap

// The raw command pane is an overlay with its own table (RAW-1); its View and
// Actions are declared in keymap.go with the others. `:` here opens the
// prompt for the next command and the pane stays under it.
var rawTable = []Binding{
	{Key: "j/k", Label: "scroll", Redis: "none", Hint: "scroll", Keys: []string{"j", "down"}, Action: MoveDown},
	{Key: "j/k", Label: "scroll", Redis: "none", Keys: []string{"k", "up"}, Action: MoveUp, Unlisted: true},
	{Key: "g/G", Label: "jump to the top / bottom", Redis: "none", Keys: []string{"g"}, Action: Top},
	{Key: "g/G", Label: "jump to the top / bottom", Redis: "none", Keys: []string{"G"}, Action: Bottom, Unlisted: true},
	{Key: "PgDn/PgUp", Label: "scroll a page", Redis: "none", Keys: []string{"pgdown"}, Action: PageDown},
	{Key: "PgDn/PgUp", Label: "scroll a page", Redis: "none", Keys: []string{"pgup"}, Action: PageUp, Unlisted: true},
	{Key: ":", Label: "next raw command", Redis: "the command you type", Hint: "command", Keys: []string{":"}, Action: Command},
	{Key: "Esc", Label: "close the pane", Redis: "none", Hint: "close", Keys: []string{"esc"}, Action: CloseRaw},
}
