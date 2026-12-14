package msg

import (
	"strconv"
	"strings"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/layout"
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
	RawRewritten   = "→ " // before the command tardis sends instead of the one typed
	RawCancelled   = "cancelled"
)

// RawReadOnlyFor is the refusal of a write in read-only mode (READ-2): the
// command's name, as typed in upper case.
func RawReadOnlyFor(name string) string { return "read-only mode: " + name + " would change data" }

// ReadOnlyBlocked is the flash for a write key pressed in read-only mode (READ-1).
func ReadOnlyBlocked() flash.Message { return warn("read-only mode") }

// ReadOnlyHelpNote is the one line the help modal shows in read-only mode (READ-1).
const ReadOnlyHelpNote = "read-only mode: write keys are off"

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

// The dialogs of the guarded commands (RAW-5, RAW-6).
const (
	// RawDelNote is the warning of the confirm dialog for a DEL (rewritten to UNLINK).
	RawDelNote       = "DEL is sent as UNLINK: the server frees the keys in the background"
	TypeBackTitle    = "Confirm flush"
	LargeReadTitle   = "Large value"
	LargeReadWarning = "Reading it all at once could block the server, so tardis does not send it."
	LargeReadAsk     = "Open it in the paged view?  [y/n]"
)

// FlushWarning is the first line of the type-back dialog. name is FLUSHDB or
// FLUSHALL as typed; db is the selected database's name (db0).
func FlushWarning(name, db string) string {
	if strings.EqualFold(name, "FLUSHALL") {
		return strings.ToUpper(name) + " deletes every key in every database."
	}
	return strings.ToUpper(name) + " deletes every key in " + db + "."
}

// TypeBackSends names the exact command the dialog will send.
func TypeBackSends(cmd string) string { return "Sends: " + cmd }

// TypeBackAsk is the prompt of the type-back line; the text typed follows it.
func TypeBackAsk(want string) string { return "Type " + want + " to confirm: " }

// TooBig says how big a value is, in the large-read dialog. name is the key;
// field is the hash field of an HGET or HMGET, empty for the whole key.
func TooBig(name, field string, n int64, unit string) string {
	subject := layout.EscapeName(name)
	if field != "" {
		subject = "field " + layout.EscapeName(field) + " of " + subject
	}
	if unit == "bytes" {
		return subject + " is " + Thousands(n) + " bytes."
	}
	return subject + " has " + Thousands(n) + " " + unit + "."
}

// Thousands writes n with commas: 5,000,000.
func Thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// RawBusy is flashed when a guarded command's dialog is ready but another
// prompt or overlay has the screen: nothing was sent. Short, as the border cuts it.
func RawBusy(cmd string) flash.Message {
	return warn("not run: screen busy: " + layout.EscapeName(cmd))
}

// RawDone is for a raw write Redis accepted, pushed only in minimal mode
// (rawWrote, MIN-3): minimal hides info flashes in its header, so this
// text is seen only as the entry the command-bar latch attaches to, and
// if the user toggles back to full while it is front. In full mode a raw
// write shows no flash (the pane and the always-visible bar suffice).
func RawDone(display string) flash.Message {
	return info(layout.EscapeName(display) + " done")
}

// RawSizeFailed heads the pane's line for a size check that failed.
const RawSizeFailed = "size check failed, nothing sent"

// RawSizeUnavailable is the pane's line when the server refused the size
// command a guard check needs: the read is refused, never sent unbounded.
func RawSizeUnavailable(cmd string) string {
	return "size check not available on this instance; " + layout.EscapeName(strings.ToUpper(cmd)) + " refused"
}

// More refusals of the review round: reads whose reply or work grows with the
// data or with a number the user types (VIEW-2, NFR-4).
const (
	RawEmpty       = "empty command"
	RawDelNoKey    = "DEL needs at least one key"
	RawStreamArgs  = "XREAD and XREADGROUP take their options (GROUP, COUNT, BLOCK, NOACK) before STREAMS; this one could not be read"
	RawArity       = "wrong number of arguments for this form"
	RawCommandDump = "name the commands you want, for example COMMAND INFO get: a full dump of COMMAND is not sent from tardis"
	RawTooManyKeys = "too many keys: 20 at most, so each can be size-checked first"
	RawCountRange  = "the count must be between 1 and 1,000 (a negative count repeats members and a huge one is as large as the data)"
	RawXinfoFull   = "XINFO STREAM FULL needs COUNT between 1 and 100"
	RawHeavy       = RawAdmin + ": its work or memory grows with the size of the values (O(N*M) or a whole sort)"
	RawNumKeys     = "the number of keys must be a whole number that matches the keys given, so each can be size-checked first"
	RawPending     = "XPENDING with a range needs a COUNT of at most 1,000"
	RawBoundedMore = "bounded view: more elements exist than were read"
)

// RawScanRepeated follows the `→` command of a scan that was repeated to cursor 0.
const RawScanRepeated = "  (repeated to cursor 0)"

// TooBigTogether says how big several keys are, read together.
func TooBigTogether(names []string, n int64, unit string) string {
	esc := make([]string, len(names))
	for i, k := range names {
		esc[i] = layout.EscapeName(k)
	}
	return strings.Join(esc, ", ") + " have " + Thousands(n) + " " + unit + " together."
}
