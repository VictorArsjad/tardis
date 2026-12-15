package msg

// Status and empty-state texts of the panes (no leading padding: layout adds it).
const (
	Scanning         = "scanning…" // the keys title while a SCAN page loads (KEYS-12)
	Loading          = "loading…"  // the value pane while a key is read
	Empty            = "(empty)"   // a value with nothing to show
	UnsupportedLabel = "unsupported type"
	TTLGone          = "(gone)" // TTL -2: the key vanished after SCAN
)
