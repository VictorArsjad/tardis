package msg

import (
	"fmt"
)

// Notes say why a format could not be honoured; the value package returns them
// as the note of Lines and the app shows each as a flash (FormatNote).
const (
	NotJSONNote = "not valid JSON"
	TooBigNote  = "JSON too deep/large to pretty-print"
)

// KeyGone is for a key that disappeared while it was open or being opened
// (VIEW-12). Compare KeyMissing.
func KeyGone(name string) Flash {
	return warn(fmt.Sprintf("key %s no longer exists", EscapeName(name)))
}

// EndOfValue is for `m` at the last page, or a page read that found no bytes.
func EndOfValue() Flash { return info("end of value") }

// FormatNote shows a Lines note.
func FormatNote(note string) Flash { return info(note) }

// OpenFailed is a Redis error while opening a key.
func OpenFailed(err error) Flash { return fail(err.Error()) }

// MoreFailed is a Redis error while reading the next page of a value.
func MoreFailed(err error) Flash { return fail(err.Error()) }
