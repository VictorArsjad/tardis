package msg

import (
	"fmt"
)

// Capped is shown when the list reaches its limit (KEYS-9).
const Capped = "list capped, narrow your filter"

// CappedFlash is Capped as a warning.
func CappedFlash() Flash { return warn(Capped) }

// Unsupported is for a key tardis cannot open (KEYS-7).
func Unsupported(name string) Flash {
	return info(fmt.Sprintf("%s has an unsupported type; tardis cannot open it", EscapeName(name)))
}

// KeyMissing is for an exact-name filter that EXISTS answered 0 (KEYS-11). It
// is not KeyGone: nothing was open.
func KeyMissing(name string) Flash {
	return info(fmt.Sprintf("key %s does not exist (EXISTS → 0)", EscapeName(name)))
}

// KeyWrongType is for an exact-name filter whose key exists but is not what
// the filter pins (KEYS-11).
func KeyWrongType(name, typ string) Flash {
	return info(fmt.Sprintf("key %s exists but is a %s", EscapeName(name), typ))
}

// SparseStretch is for a load that gave up after many empty SCAN pages.
func SparseStretch() Flash { return info("no keys in this stretch, press m") }

// ScanFailed is a SCAN or EXISTS error of the keys list; err already names the
// command ("SCAN failed: …").
func ScanFailed(err error) Flash { return fail(err.Error()) }
