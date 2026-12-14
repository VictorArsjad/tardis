package msg

import (
	"fmt"
	"strings"
	"time"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// RefreshFailed is for an INFO/DBSIZE reply the header could not use, shown
// as a warning; err's text is the reason.
func RefreshFailed(err error) flash.Message { return warn(err.Error()) }

// TimedOut is for a command that hit the call timeout (NFR-15). It names the
// command only (the first word, upper case), not its arguments.
func TimedOut(display string, after time.Duration) flash.Message {
	name := "command"
	if f := strings.Fields(display); len(f) > 0 {
		name = strings.ToUpper(layout.EscapeName(f[0]))
	}
	return fail(fmt.Sprintf("%s timed out after %s", name, after))
}

// ConnectionLost is for a command that failed because the connection is gone;
// tardis keeps retrying in the background (NFR-17).
func ConnectionLost() flash.Message { return fail("connection lost, retrying…") }

// Reconnected is for the first PING that works again after a loss.
func Reconnected() flash.Message { return info("reconnected") }
