package msg

import (
	"github.com/VictorArsjad/tardis/internal/flash"
)

// The raw command pane (RAW-1, RAW-3). The reply labels are redis-cli's own.
const (
	RawTitle     = "raw command"
	RawPrompt    = ": "                         // before the echoed command
	RawNil       = "(nil)"                      // a nil reply
	RawEmptyList = "(empty array)"              // an array with no elements
	RawEmptyMap  = "(empty hash)"               // a map with no entries
	RawInteger   = "(integer) "                 // before an integer reply
	RawDouble    = "(double) "                  // before a RESP3 double
	RawTrue      = "(true)"                     // RESP3 booleans
	RawFalse     = "(false)"                    //
	RawError     = "(error) "                   // before an error reply
	RawCut       = "…"                          // ends a bulk string cut at the byte bound
	RawTruncated = "… truncated at 1,000 items" // the note after a reply cut at the item limit
)

// RawNotYet is why every raw command off the built-in allowlist is refused
// until the guards land (ticket 19 removes it).
const RawNotYet = "not available yet: raw commands are limited to read-only ones until guards land"

// RawRangeUnbounded is why a GETRANGE that could read a whole string is refused.
const RawRangeUnbounded = "GETRANGE needs a bounded range (0 <= start <= end, under 64 KB)"

// RawRefusedLine is the pane's line for a refused command.
func RawRefusedLine(reason string) string { return "✗ " + reason }

// RawTryLine is the pane's hint line under a refusal.
func RawTryLine(hint string) string { return "  Try:  " + hint }

// RawParseFailed is for a `:` line that cannot be split into arguments; nothing
// was sent.
func RawParseFailed(err error) flash.Message { return fail("cannot parse the command: " + err.Error()) }
