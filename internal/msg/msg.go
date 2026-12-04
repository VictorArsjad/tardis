// Package msg owns the wording of what the user reads in a flash, in the
// command bar's result line, in the status and empty-state texts of the
// panes and the log, and in the full-screen cluster message (cluster.go).
//
// What is convention and what is enforced:
//   - Convention: every string the user reads in a flash or the command bar
//     comes from here, and tests assert literals (they never compare screen
//     text against these functions, or a wording change would pass unnoticed).
//   - Enforced: TestFlashMessagesAreBuiltOnlyHere fails when non-test code
//     outside this package and internal/flash builds a flash.Message, so a
//     flash cannot get a level other than the one its constructor here gives.
//
// A flash is a flash.Message: its level travels with its text. The files group
// the messages by area: keys.go, value.go, command.go, log.go, header.go and
// status.go (the plain status texts).
//
// Two key messages look alike and mean different things, on purpose:
//   - KeyGone: a key that was open (or was being opened) disappeared in
//     between ("no longer exists").
//   - KeyMissing: the exact name the user typed as a filter was answered with
//     EXISTS → 0 ("does not exist (EXISTS → 0)", KEYS-11).
//
// Errors stay Go errors in the package that makes them. The *Failed
// constructors choose the level of the flash and pass the error's text
// through (SelectFailed adds its own prefix); each error keeps its own short
// Error() text for logs and wrapping.
//
// Import graph: layout and value are leaves; msg imports flash, layout and
// value; keys and app import msg. msg must not import keys or app, and flash
// must not import msg.
package msg

import "github.com/VictorArsjad/tardis/internal/flash"

func info(text string) flash.Message { return flash.Message{Level: flash.Info, Text: text} }
func warn(text string) flash.Message { return flash.Message{Level: flash.Warn, Text: text} }
func fail(text string) flash.Message { return flash.Message{Level: flash.Error, Text: text} }
