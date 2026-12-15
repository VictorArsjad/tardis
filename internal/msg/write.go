package msg

import (
	"fmt"
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// The confirm dialog (EDIT-1) and the writes behind it (EDIT-2, 6, 7).
const (
	ConfirmTitle    = "Confirm write"
	ConfirmQuestion = "?  [y/N]" // after the last command shown; No is the default
)

// maxPromptName is how many cells of a key name a prompt shows: a long name
// must not push the text being typed off the line.
const maxPromptName = 32

func shortName(name string) string {
	e := layout.EscapeName(name)
	if r := []rune(e); len(r) > maxPromptName {
		return string(r[:maxPromptName-1]) + "…"
	}
	return e
}

// TTLPrompt is the prompt line of `t`.
func TTLPrompt(name string) string { return "TTL seconds for " + shortName(name) + ": " }

// RenamePrompt is the prompt line of `r`.
func RenamePrompt(name string) string { return "rename " + shortName(name) + " to: " }

// BadTTL is for a TTL input that is not 1 or more whole seconds, empty or -1.
func BadTTL() flash.Message {
	return fail("TTL must be whole seconds, 1 or more")
}

// RenameEmpty is for `r` with no new name.
func RenameEmpty() flash.Message { return fail("new name is empty") }

// RenameSame is for `r` with the name the key already has.
func RenameSame() flash.Message { return fail("new name is the same as the old one") }

// Overwrite is the warning line of the RENAME dialog: RENAMENX found the new
// name taken (EDIT-7).
func Overwrite(name string) string {
	return layout.EscapeName(name) + " exists and will be overwritten (data loss)"
}

// KeyDeleted is for a key removed while its value was open.
func KeyDeleted(name string) flash.Message {
	return info(fmt.Sprintf("deleted %s", layout.EscapeName(name)))
}

// KeyNameTooLong is for a key name too big for a terminal's clipboard escape.
func KeyNameTooLong(n int) flash.Message {
	return warn(fmt.Sprintf("key name too long to copy (%d bytes)", n))
}

// IsReadOnlyReplica reports whether err is a replica's READONLY refusal
// (READ-5) — the one sniff both WriteFailed and the raw path share.
func IsReadOnlyReplica(err error) bool { return strings.HasPrefix(err.Error(), "READONLY") }

// WriteFailed is a Redis error of a write, shown as an error. A replica's
// READONLY gets its own wording (READ-5); other errors pass through.
func WriteFailed(err error) flash.Message {
	if IsReadOnlyReplica(err) {
		return fail("READONLY: this is a read-only replica")
	}
	return fail(err.Error())
}

// RenameTaken is for a RENAMENX that answered 0 while the user was in
// something else, so no overwrite dialog was opened.
func RenameTaken(name string) flash.Message {
	return info(fmt.Sprintf("%s already exists, nothing was renamed", layout.EscapeName(name)))
}

// UnexpectedReply is for a reply that is not what the command can answer.
func UnexpectedReply(cmd string, v any) flash.Message {
	return fail(fmt.Sprintf("%s: unexpected reply %v", cmd, layout.EscapeName(fmt.Sprint(v))))
}

// WriteUncertain is for a write that hit a timeout or a lost connection: the
// command may have reached Redis, so the user is told it may have applied or
// not, and checks (NFR-15, NFR-17).
func WriteUncertain(display string, why executor.Fault) flash.Message {
	name := "command"
	if f := strings.Fields(display); len(f) > 0 {
		name = strings.ToUpper(layout.EscapeName(f[0]))
	}
	reason := "timed out"
	if why == executor.FaultNetwork {
		reason = "connection lost"
	}
	return fail(fmt.Sprintf("%s may not have applied (%s)", name, reason))
}
