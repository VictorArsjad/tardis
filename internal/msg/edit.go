package msg

import (
	"fmt"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// The editor and the edits behind it (EDIT-3, 4, 5, 9, 10).

// EditTitle is the editor's title for a whole value: a string.
func EditTitle(key, typ string) string {
	return fmt.Sprintf("Edit %s (%s)", layout.EscapeName(key), typ)
}

// EditFieldTitle is the editor's title for one field of a hash.
func EditFieldTitle(key, field string) string {
	return fmt.Sprintf("Edit %s › %s", layout.EscapeName(key), layout.EscapeName(field))
}

// FieldPrompt is the prompt line of `a` on a hash.
const FieldPrompt = "field name: "

// FieldEmpty is for `a` with no field name.
func FieldEmpty() flash.Message { return fail("field name is empty") }

// Unchanged is for ctrl-s on text that equals what was read: nothing is sent.
func Unchanged() flash.Message { return info("unchanged") }

// BinaryNoEdit is for a value that is not valid UTF-8: the editor shows text,
// so saving it would change bytes.
func BinaryNoEdit() flash.Message { return warn("binary value: editing is not supported in v1") }

// TooLargeToEdit is for a string larger than one page.
func TooLargeToEdit(n int64) flash.Message {
	return warn(fmt.Sprintf("value too large to edit (%d bytes)", n))
}

// PartialNoEdit is for a hash value the window holds only a prefix of.
func PartialNoEdit() flash.Message {
	return warn("value too large to edit (this view holds only the start of it)")
}

// JSONInvalid is the editor's warning line; it never blocks saving (EDIT-10).
func JSONInvalid(line int) string {
	return fmt.Sprintf("not valid JSON (line %d), you can still save", line)
}

// Abbrev ends a shortened argument in the confirm dialog: how many bytes it
// really is.
func Abbrev(n int) string { return fmt.Sprintf("…(%d bytes)", n) }

// BackOnFirstPage is for a write on a later page of a large hash: the value is
// read again from its first page and the edited field is not in it.
func BackOnFirstPage() flash.Message {
	return info("view is back at the first page")
}
