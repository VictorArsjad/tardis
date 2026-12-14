package msg

import (
	"github.com/VictorArsjad/tardis/internal/flash"
)

// The raw command pane (RAW-1, RAW-3). The reply labels are redis-cli's own.
const (
	RawTitle     = "raw command"
	RawPrompt    = ": "            // before the echoed command
	RawNil       = "(nil)"         // a nil reply
	RawEmptyList = "(empty array)" // an array with no elements
	RawEmptyMap  = "(empty hash)"  // a map with no entries
	RawInteger   = "(integer) "    // before an integer reply
	RawBigNumber = "(big number) "
	RawDouble    = "(double) "                  // before a RESP3 double
	RawTrue      = "(true)"                     // RESP3 booleans
	RawFalse     = "(false)"                    //
	RawError     = "(error) "                   // before an error reply
	RawCut       = "…"                          // ends a bulk string cut at the byte bound
	RawTruncated = "… truncated at 1,000 items" // the note after a reply cut at the item limit
)

// The guard's refusals (RAW-5, RAW-7, RAW-9). Every class that is left out of
// v1 starts with RawAdmin, so a reader can search for one phrase.
const (
	RawKeysRefused = "KEYS scans the whole keyspace in one call and blocks the server"
	RawAdmin       = "not available in tardis v1"
	RawScript      = RawAdmin + ": server-side scripts and functions are not run from tardis"
	RawBlocking    = RawAdmin + ": a blocking command would freeze the screen"
	RawConnState   = RawAdmin + ": it changes the state of the connection tardis shares"
	RawReadOnly    = "read-only mode: this command would change data"
	RawRewritten   = "→ " // before the command tardis sends instead of the one typed
	RawCancelled   = "cancelled"
)

// RawKeysHint is the hint under a refused KEYS; pattern is the one typed.
func RawKeysHint(pattern string) string {
	return "Try: SCAN 0 MATCH " + pattern + " COUNT 200, or press / in the keys list"
}

// RawRangeUnbounded is why a GETRANGE that could read a whole string is refused.
const RawRangeUnbounded = "GETRANGE needs a bounded range (0 <= start <= end, under 64 KB)"

// RawCountUnbounded is why a SCAN family call without a sane COUNT is refused:
// Redis does the whole COUNT in one blocking call.
const RawCountUnbounded = "SCAN needs COUNT between 1 and 1000: a huge COUNT blocks the server"

// RawRefusedLine is the pane's line for a refused command.
func RawRefusedLine(reason string) string { return "✗ " + reason }

// RawParseFailed is for a `:` line that cannot be split into arguments; nothing
// was sent.
func RawParseFailed(err error) flash.Message { return fail("cannot parse the command: " + err.Error()) }

// RawListRange is why an LRANGE or ZRANGE with a negative start and a positive end is refused.
const RawListRange = "a range from a negative start to a positive end cannot be bounded: use two indexes of the same sign, under 1,000 apart"

// RawSamples is why MEMORY USAGE with SAMPLES 0 (or a huge count) is refused.
const RawSamples = "MEMORY USAGE needs SAMPLES between 1 and 1000: SAMPLES 0 walks the whole value"
