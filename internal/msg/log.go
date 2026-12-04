package msg

import (
	"fmt"

	"github.com/VictorArsjad/tardis/internal/flash"
)

// CopyTooLong is for a command too big for a terminal's clipboard escape.
func CopyTooLong(n int) flash.Message {
	return warn(fmt.Sprintf("command too long to copy (%d bytes)", n))
}

// Copied is for a command copied to the clipboard.
func Copied() flash.Message { return info("copied") }

// The log's cells and its empty state.
const (
	NoCommands = "(no commands)"
	Refused    = "refused" // the latency cell of a command tardis did not send
	Auto       = "auto"    // the mark of a command tardis sent on its own
)
