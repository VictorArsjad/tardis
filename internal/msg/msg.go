// Package msg owns every string the user reads in a flash, in the command
// bar's result line, and in the app's full-screen messages: every string the
// user reads in a flash or the command bar comes from here; tests assert
// literals (they never compare screen text against these functions, or a
// wording change would pass unnoticed).
//
// A message that is a flash is a Flash: its level travels with its text, so a
// caller cannot show the same message at another level. The files group the
// messages by area: keys.go (the keys list), value.go (the value pane),
// command.go (the `:` commands and the command bar), log.go (the command log),
// conn.go (the header's refresh).
//
// Two key messages look alike and mean different things, on purpose:
//   - KeyGone: a key that was open (or was being opened) disappeared in
//     between ("no longer exists").
//   - KeyMissing: the exact name the user typed as a filter was answered with
//     EXISTS → 0 ("does not exist (EXISTS → 0)", KEYS-11).
//
// Errors stay Go errors in the package that makes them; where one is shown,
// its wording comes from here (ScanFailed, OpenFailed, …) and the error value
// keeps its own short Error() text for logs and wrapping.
//
// msg imports flash (for Level); flash must never import msg. keys, value and
// app import msg, so msg must not import them.
package msg

import "github.com/VictorArsjad/tardis/internal/flash"

// Flash is a message and the level it is shown at (HELP-5).
type Flash struct {
	Level flash.Level
	Text  string
}

// Message is the flash queue's form of f, and what a tea.Cmd sends to the root
// model.
func (f Flash) Message() flash.Message { return flash.Message{Level: f.Level, Text: f.Text} }

func info(text string) Flash { return Flash{flash.Info, text} }
func warn(text string) Flash { return Flash{flash.Warn, text} }
func fail(text string) Flash { return Flash{flash.Error, text} }
