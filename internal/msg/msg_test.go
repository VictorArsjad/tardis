package msg_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/value"
)

// A key name goes into a message escaped (KEYS-10): a terminal escape or a
// bidi control in a name must not reach a flash as itself.
func TestKEYS10_KeyNamesAreEscapedInsideMessages(t *testing.T) {
	const name = "a\x1b[2Jb\u202ec"
	for label, f := range map[string]flash.Message{
		"KeyGone":      msg.KeyGone(name),
		"KeyMissing":   msg.KeyMissing(name),
		"KeyWrongType": msg.KeyWrongType(name, "hash"),
		"Unsupported":  msg.Unsupported(name),
	} {
		if strings.ContainsAny(f.Text, "\x1b\u202e") {
			t.Errorf("%s: raw control in %q", label, f.Text)
		}
		if !strings.Contains(f.Text, `a\x1b[2Jb\u202ec`) {
			t.Errorf("%s: escaped name missing in %q", label, f.Text)
		}
	}
	if got := msg.CmdRefused("GET a\x1b", "no\x07"); got != `GET a\x1b   ✗ refused: no\x07` {
		t.Errorf("CmdRefused = %q", got)
	}
}

// The level travels with the message, and the texts are the ones the PRD fixes.
func TestMessagesCarryTheirLevelAndText(t *testing.T) {
	err := errors.New("NOPERM")
	for _, c := range []struct {
		got   flash.Message
		level flash.Level
		text  string
	}{
		{msg.KeyGone("k"), flash.Warn, "key k no longer exists"},
		{msg.KeyMissing("k"), flash.Info, "key k does not exist (EXISTS → 0)"},
		{msg.KeyWrongType("k", "set"), flash.Info, "key k exists but is a set"},
		{msg.Unsupported("k"), flash.Info, "k has an unsupported type; tardis cannot open it"},
		{msg.Capped(), flash.Warn, "list capped, narrow your filter"},
		{msg.SparseStretch(), flash.Info, "no keys in this stretch, press m"},
		{msg.WindowCaveat(value.Caveat{Kind: value.CaveatWholeKey, Shown: 1000, Total: 5000}), flash.Info, "showing the first 1000 of 5000 (Redis returned the whole key at once)"},
		{msg.WindowCaveat(value.Caveat{Kind: value.CaveatNoRows}), flash.Info, "no elements in this stretch, press m"},
		{msg.ScanFailed(err), flash.Error, "NOPERM"},
		{msg.EndOfValue(), flash.Info, "end of value"},
		{msg.ReadFailed(err), flash.Error, "NOPERM"},
		{msg.FormatNote(value.NoteNotJSON), flash.Info, "not valid JSON"},
		{msg.FormatNote(value.NoteTooBig), flash.Info, "JSON too deep/large to pretty-print"},
		{msg.DBUsage(), flash.Error, "usage: :db <n>"},
		{msg.NotADatabase("x"), flash.Error, `"x" is not a database number`},
		{msg.SelectInProgress(), flash.Info, "SELECT in progress"},
		{msg.SelectFailed(err), flash.Error, "SELECT failed: NOPERM"},
		{msg.CopyTooLong(9), flash.Warn, "command too long to copy (9 bytes)"},
		{msg.Copied(), flash.Info, "copied"},
		{msg.RefreshFailed(err), flash.Warn, "NOPERM"},
		{msg.TimedOut("scan 0 MATCH *", 5*time.Second), flash.Error, "SCAN timed out after 5s"},
		{msg.TimedOut("", 5*time.Second), flash.Error, "command timed out after 5s"},
		{msg.ConnectionLost(), flash.Error, "connection lost, retrying…"},
		{msg.WriteUncertain("unlink k", executor.FaultTimeout), flash.Error, "UNLINK may not have applied (timed out)"},
		{msg.WriteUncertain("set k v", executor.FaultNetwork), flash.Error, "SET may not have applied (connection lost)"},
		{msg.Reconnected(), flash.Info, "reconnected"},
		{msg.BadTTL(), flash.Error, "TTL must be whole seconds, 1 or more"},
		{msg.RenameEmpty(), flash.Error, "new name is empty"},
		{msg.RenameSame(), flash.Error, "new name is the same as the old one"},
		{msg.KeyDeleted("k"), flash.Info, "deleted k"},
		{msg.RenameTaken("k"), flash.Info, "k already exists, nothing was renamed"},
		{msg.UnexpectedReply("RENAMENX", int64(2)), flash.Error, "RENAMENX: unexpected reply 2"},
		{msg.KeyNameTooLong(9), flash.Warn, "key name too long to copy (9 bytes)"},
		{msg.WriteFailed(err), flash.Error, "NOPERM"},
		{msg.WriteFailed(errors.New("READONLY You can't write against a read only replica.")), flash.Error, "READONLY: this is a read-only replica"},
		{msg.RawParseFailed(errors.New("unbalanced quotes in the command")), flash.Error, "cannot parse the command: unbalanced quotes in the command"},
	} {
		if c.got.Level != c.level || c.got.Text != c.text {
			t.Errorf("got {%v %q}, want {%v %q}", c.got.Level, c.got.Text, c.level, c.text)
		}
	}
}

func TestCommandBarLines(t *testing.T) {
	if got := msg.CmdOK("GET k", 1, 1500*time.Microsecond); got != "GET k   ✓ 1 item  1.5ms" {
		t.Errorf("CmdOK = %q", got)
	}
	if got := msg.CmdOK("SCAN 0", 3, 2*time.Second); got != "SCAN 0   ✓ 3 items  2.00s" {
		t.Errorf("CmdOK = %q", got)
	}
	if got := msg.CmdFailed("GET k", "WRONGTYPE", time.Millisecond); got != "GET k   ✗ WRONGTYPE  1.0ms" {
		t.Errorf("CmdFailed = %q", got)
	}
}

// The plain texts are literal too: a rewording shows up here.
func TestStatusTexts(t *testing.T) {
	for got, want := range map[string]string{
		msg.Scanning: "scanning…", msg.Loading: "loading…", msg.Empty: "(empty)",
		msg.UnsupportedLabel: "unsupported type", msg.TTLGone: "(gone)",
		msg.RawTruncated: "… truncated at 1,000 items", msg.RawNotYet: "not available yet: raw commands are limited to read-only ones until guards land",
		msg.RawTitle: "raw command", msg.RawNil: "(nil)", msg.RawEmptyList: "(empty array)", msg.RawInteger: "(integer) ", msg.RawError: "(error) ",
		msg.NoCommands: "(no commands)", msg.Refused: "refused", msg.Auto: "auto",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestWriteTexts(t *testing.T) {
	long := strings.Repeat("k", 100)
	for got, want := range map[string]string{
		msg.ConfirmTitle: "Confirm write", msg.ConfirmQuestion: "?  [y/N]",
		msg.TTLPrompt("a\x1b"):     `TTL seconds for a\x1b: `,
		msg.RenamePrompt("user:1"): "rename user:1 to: ",
		msg.RenamePrompt(long):     "rename " + strings.Repeat("k", 31) + "… to: ",
		msg.Overwrite("b"):         "b exists and will be overwritten (data loss)",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// The editor's wording (EDIT-3, 4, 9, 10), asserted as literals.
func TestEDIT_EditorMessagesAreTheOnesTheTicketFixes(t *testing.T) {
	for _, c := range []struct {
		got  string
		want string
	}{
		{msg.EditTitle("k", "string"), "Edit k (string)"},
		{msg.EditFieldTitle("user:1", "e\x1b"), `Edit user:1 › e\x1b`},
		{msg.Unchanged().Text, "unchanged"},
		{msg.BinaryNoEdit().Text, "binary value: editing is not supported in v1"},
		{msg.TooLargeToEdit(70000).Text, "value too large to edit (70000 bytes)"},
		{msg.PartialNoEdit().Text, "value too large to edit (this view holds only the start of it)"},
		{msg.FieldEmpty().Text, "field name is empty"},
		{msg.JSONInvalid(3), "not valid JSON (line 3), you can still save"},
		{msg.Abbrev(1000), "…(1000 bytes)"},
		{msg.FieldPrompt, "field name: "},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if msg.BinaryNoEdit().Level != flash.Warn || msg.FieldEmpty().Level != flash.Error || msg.Unchanged().Level != flash.Info {
		t.Error("wrong levels")
	}
}

func TestEDIT11_BackOnFirstPageIsAnInfo(t *testing.T) {
	if f := msg.BackOnFirstPage(); f.Text != "view is back at the first page" || f.Level != flash.Info {
		t.Errorf("%+v", f)
	}
}
