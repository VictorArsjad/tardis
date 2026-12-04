package msg

import "github.com/VictorArsjad/tardis/internal/flash"

// RefreshFailed is for an INFO/DBSIZE reply the header could not use, shown
// as a warning; err's text is the reason.
func RefreshFailed(err error) flash.Message { return warn(err.Error()) }
