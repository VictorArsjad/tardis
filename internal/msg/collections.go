package msg

import (
	"fmt"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// The edits of lists, sets and sorted sets, and the new-key wizard (EDIT-3,
// 4, 5).

// EditItemTitle is the editor's title for one item of a list.
func EditItemTitle(key string, index string) string {
	return fmt.Sprintf("Edit %s › item %s", layout.EscapeName(key), index)
}

// AddTitle is the editor's title for a new element: what is "list item",
// "set member" or "sorted set member".
func AddTitle(key, what string) string {
	return fmt.Sprintf("Add to %s (%s)", layout.EscapeName(key), what)
}

// ScorePrompt is the prompt line of `e` on a sorted set member.
func ScorePrompt(member string) string { return "score for " + shortName(member) + ": " }

// ScoreNewPrompt is the prompt line for the score of a member being added.
const ScoreNewPrompt = "score: "

// ScoreBad is for a score Redis would refuse.
func ScoreBad() flash.Message {
	return fail("score must be a number (inf and -inf are fine, nan is not)")
}

// ItemChanged is for a list whose item at the index is not the one the row
// showed: the list moved, or the item was changed.
func ItemChanged() flash.Message { return warn("item changed, reload") }

// ItemTooLargeToDelete is for a list item the window holds only a prefix of.
func ItemTooLargeToDelete() flash.Message {
	return warn("item too large to delete safely (this view holds only the start of it)")
}

// TombstoneLeft is for a list delete whose LSET went through and whose LREM
// failed: the placeholder is still in the list. The index and the placeholder
// come first: a flash is cut to the room the border has, and the error is the
// part that can go.
func TombstoneLeft(err error, index, tombstone string) flash.Message {
	return fail(fmt.Sprintf("index %s keeps %s (LREM failed: %s)", index, tombstone, err))
}

// MemberInSet is the dialog's note for a member added to a set that has it.
func MemberInSet() string { return "already in the set; adding it changes nothing" }

// MemberInSetOnEdit is the dialog's note for a set member renamed to one the
// set has.
func MemberInSetOnEdit() string {
	return "already in the set; the old member will just be removed"
}

// MemberInZSet is the dialog's note for a sorted set member that is there.
func MemberInZSet(score string) string {
	return "already in the sorted set; its score will be set to " + layout.EscapeName(score)
}

// The new-key wizard.

// NewKeyPrompt is the prompt line of `a` in the keys list.
const NewKeyPrompt = "new key name: "

// KeyNameEmpty is for `a` with no key name.
func KeyNameEmpty() flash.Message { return fail("key name is empty") }

// ChooserTitle is the type chooser's title.
func ChooserTitle(name string) string {
	return fmt.Sprintf("New key %s: data type", layout.EscapeName(name))
}

// TypeLabel is a key type as the chooser names it.
func TypeLabel(typ string) string {
	if typ == "zset" {
		return "sorted set"
	}
	return typ
}

// NewKeyTitle is the editor's title for the first value of a new key.
func NewKeyTitle(name, what string) string {
	return fmt.Sprintf("New key %s (%s)", layout.EscapeName(name), what)
}

// KeyExists is for a new key whose name is taken: nothing was written.
func KeyExists() flash.Message { return warn("key already exists, nothing written") }

// KeyCreated is for a key the wizard wrote.
func KeyCreated(name string) flash.Message {
	return info("created " + layout.EscapeName(name))
}
