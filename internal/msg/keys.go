package msg

import (
	"fmt"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// Capped is shown when the list reaches its limit (KEYS-9).
func Capped() flash.Message { return warn("list capped, narrow your filter") }

// Unsupported is for a key tardis cannot open (KEYS-7).
func Unsupported(name string) flash.Message {
	return info(fmt.Sprintf("%s has an unsupported type; tardis cannot open it", layout.EscapeName(name)))
}

// KeyMissing is for an exact-name filter that EXISTS answered 0 (KEYS-11). It
// is not KeyGone: nothing was open.
func KeyMissing(name string) flash.Message {
	return info(fmt.Sprintf("key %s does not exist (EXISTS → 0)", layout.EscapeName(name)))
}

// KeyWrongType is for an exact-name filter whose key exists but is not what
// the filter pins (KEYS-11).
func KeyWrongType(name, typ string) flash.Message {
	return info(fmt.Sprintf("key %s exists but is a %s", layout.EscapeName(name), typ))
}

// SparseStretch is for a load that gave up after many empty SCAN pages.
func SparseStretch() flash.Message { return info("no keys in this stretch, press m") }

// ScanFailed is a SCAN or EXISTS error of the keys list, shown as an error;
// err already names the command ("SCAN failed: …").
func ScanFailed(err error) flash.Message { return fail(err.Error()) }
