package msg

import "fmt"

// CopyTooLong is for a command too big for a terminal's clipboard escape.
func CopyTooLong(n int) Flash {
	return warn(fmt.Sprintf("command too long to copy (%d bytes)", n))
}

// Copied is for a command copied to the clipboard.
func Copied() Flash { return info("copied") }
