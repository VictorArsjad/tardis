package msg

import (
	"fmt"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/value"
)

// KeyGone is for a key that disappeared while it was open or being opened
// (VIEW-12). Compare KeyMissing.
func KeyGone(name string) flash.Message {
	return warn(fmt.Sprintf("key %s no longer exists", layout.EscapeName(name)))
}

// OrderLabel is a stream's order as the title shows it.
func OrderLabel(o value.Order) string {
	if o == value.Newest {
		return "newest first"
	}
	return "oldest first"
}

// EndOfValue is for `m` at the last page, or a page read that found no bytes.
func EndOfValue() flash.Message { return info("end of value") }

// FormatNote says why a format could not be honoured. NoteNone has nothing to
// say: it returns the zero Message, and callers do not show it.
func FormatNote(n value.Note) flash.Message {
	switch n {
	case value.NoteNotJSON:
		return info("not valid JSON")
	case value.NoteTooBig:
		return info("JSON too deep/large to pretty-print")
	}
	return flash.Message{}
}

// ReadFailed is a Redis error while opening a key or reading the next page of
// a value, shown as an error.
func ReadFailed(err error) flash.Message { return fail(err.Error()) }

// WindowCaveat is what the user is told of a window that is not what it seems.
// CaveatNone has nothing to say: it returns the zero Message.
func WindowCaveat(c value.Caveat) flash.Message {
	switch c.Kind {
	case value.CaveatWholeKey:
		return info(fmt.Sprintf("showing the first %d of %d (Redis returned the whole key at once)", c.Shown, c.Total))
	case value.CaveatNoRows:
		return info("no elements in this stretch, press m")
	}
	return flash.Message{}
}
