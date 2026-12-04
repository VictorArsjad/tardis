package msg

// RefreshFailed is for an INFO/DBSIZE reply the header could not use; err's
// text is the reason.
func RefreshFailed(err error) Flash { return warn(err.Error()) }
