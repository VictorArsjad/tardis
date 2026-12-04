package msg_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/msg"
)

// A key name goes into a message escaped (KEYS-10): a terminal escape or a
// bidi control in a name must not reach a flash as itself.
func TestKEYS10_KeyNamesAreEscapedInsideMessages(t *testing.T) {
	const name = "a\x1b[2Jb\u202ec"
	for label, f := range map[string]msg.Flash{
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
		got   msg.Flash
		level flash.Level
		text  string
	}{
		{msg.KeyGone("k"), flash.Warn, "key k no longer exists"},
		{msg.KeyMissing("k"), flash.Info, "key k does not exist (EXISTS → 0)"},
		{msg.KeyWrongType("k", "set"), flash.Info, "key k exists but is a set"},
		{msg.Unsupported("k"), flash.Info, "k has an unsupported type; tardis cannot open it"},
		{msg.CappedFlash(), flash.Warn, "list capped, narrow your filter"},
		{msg.SparseStretch(), flash.Info, "no keys in this stretch, press m"},
		{msg.ScanFailed(err), flash.Error, "NOPERM"},
		{msg.EndOfValue(), flash.Info, "end of value"},
		{msg.OpenFailed(err), flash.Error, "NOPERM"},
		{msg.MoreFailed(err), flash.Error, "NOPERM"},
		{msg.FormatNote(msg.NotJSONNote), flash.Info, "not valid JSON"},
		{msg.NotImplemented(), flash.Info, "not implemented yet"},
		{msg.DBUsage(), flash.Error, "usage: :db <n>"},
		{msg.NotADatabase("x"), flash.Error, `"x" is not a database number`},
		{msg.SelectInProgress(), flash.Info, "SELECT in progress"},
		{msg.SelectFailed(err), flash.Error, "SELECT failed: NOPERM"},
		{msg.CopyTooLong(9), flash.Warn, "command too long to copy (9 bytes)"},
		{msg.Copied(), flash.Info, "copied"},
		{msg.RefreshFailed(err), flash.Warn, "NOPERM"},
	} {
		if c.got.Level != c.level || c.got.Text != c.text {
			t.Errorf("got {%v %q}, want {%v %q}", c.got.Level, c.got.Text, c.level, c.text)
		}
		if m := c.got.Message(); m.Level != c.level || m.Text != c.text {
			t.Errorf("Message() = %+v, want level %v text %q", m, c.level, c.text)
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
