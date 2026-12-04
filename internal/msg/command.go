package msg

import (
	"fmt"
	"time"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// NotImplemented is for a `:` line that is not an internal command (RAW-4).
func NotImplemented() flash.Message { return info("not implemented yet") }

// DBUsage is for `:db` with no argument or too many.
func DBUsage() flash.Message { return fail("usage: :db <n>") }

// NotADatabase is for `:db x` where x is not a database number.
func NotADatabase(arg string) flash.Message {
	return fail(fmt.Sprintf("%q is not a database number", arg))
}

// SelectInProgress is for a `:db` typed while a SELECT is in flight.
func SelectInProgress() flash.Message { return info("SELECT in progress") }

// SelectFailed is for a SELECT that Redis refused.
func SelectFailed(err error) flash.Message { return fail("SELECT failed: " + err.Error()) }

// CmdRefused is the command bar's line for a command tardis refused to send.
func CmdRefused(display, reason string) string {
	return fmt.Sprintf("%s   ✗ refused: %s", layout.EscapeName(display), layout.EscapeName(reason))
}

// CmdFailed is the command bar's line for a command Redis answered with an error.
func CmdFailed(display, reason string, d time.Duration) string {
	return fmt.Sprintf("%s   ✗ %s  %s", layout.EscapeName(display), layout.EscapeName(reason), Latency(d))
}

// CmdOK is the command bar's line for a command that succeeded.
func CmdOK(display string, items int, d time.Duration) string {
	noun := "items"
	if items == 1 {
		noun = "item"
	}
	return fmt.Sprintf("%s   ✓ %d %s  %s", layout.EscapeName(display), items, noun, Latency(d))
}

// Latency is a duration the way the command bar and the log show it: number
// formatting both use, so it lives here with the command bar line.
func Latency(d time.Duration) string {
	if d >= time.Second {
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
	return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
}
