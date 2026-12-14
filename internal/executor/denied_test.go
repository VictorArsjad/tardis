package executor_test

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// TestCAP1_DeniedMatcher holds the one function that decides that a server
// reply means "this instance does not serve that command" (CAP-1).
func TestCAP1_DeniedMatcher(t *testing.T) {
	yes := []string{
		"ERR unknown command 'MEMORY', with args beginning with: 'USAGE' 'k' ",
		"ERR unknown command `MEMORY`, with args beginning with: `USAGE`, `k`,",
		"NOPERM this user has no permissions to run the 'info' command",
		"NOPERM User tardis has no permissions to run the 'dbsize' command",
		"NOPERM this user has no permissions to run the 'unlink' command or its subcommand",
		"ERR unknown command",
		"ERR This command is disabled.",
		"ERR this command is disabled by the administrator",
		"ERR command not allowed",
		"ERR command not allowed when used in this context",
		"ERR unknown subcommand 'docs'. Try COMMAND HELP.",
		"ERR Unknown subcommand or wrong number of arguments for 'docs'. Try COMMAND HELP.",
		"ERR command not supported",
		"err UNKNOWN COMMAND 'x'",
	}
	for _, s := range yes {
		if !executor.DeniedText(s) {
			t.Errorf("%q is not read as a denied command", s)
		}
	}
	no := []string{
		"",
		"WRONGTYPE Operation against a key holding the wrong kind of value",
		"READONLY You can't write against a read only replica.",
		"LOADING Redis is loading the dataset in memory",
		"ERR wrong number of arguments for 'get' command",
		"ERR syntax error",
		"NOPERM No permissions to access a key",
		"NOPERM this user has no permissions to access one of the keys used as arguments",
		"NOPERM No permissions to access a channel",
		"BUSY Redis is busy running a script",
		"MOVED 3999 127.0.0.1:6381",
		"dial tcp 127.0.0.1:6379: connect: connection refused",
		"EOF",
	}
	for _, s := range no {
		if executor.DeniedText(s) {
			t.Errorf("%q is read as a denied command", s)
		}
	}
}

// A network fault is never a missing command, whatever its text says.
func TestCAP1_DeniedIsNotANetworkFault(t *testing.T) {
	for _, err := range []error{io.EOF, errors.New("read tcp: connection reset by peer"), context.DeadlineExceeded, errors.New("dial tcp: i/o timeout; unknown command")} {
		if executor.Denied(err) {
			t.Errorf("%v is read as a denied command", err)
		}
	}
	if executor.Denied(nil) {
		t.Error("nil is a denied command")
	}
	if !executor.Denied(errors.New("NOPERM this user has no permissions to run the 'info' command")) {
		t.Error("a scripted NOPERM is not denied")
	}
}

// The recorder marks the record, once, and a refusal is not a server reply.
func TestCAP1_RecorderMarksDeniedRecords(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("INFO", executor.Reply{Err: errors.New("NOPERM this user has no permissions to run the 'info' command")}, 0)
	f.Script("GET", executor.Reply{Err: errors.New("WRONGTYPE nope")}, 0)
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	f.Do(context.Background(), executor.Cmd{Args: []any{"INFO"}})
	f.Do(context.Background(), executor.Cmd{Args: []any{"GET", "k"}})
	f.Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
	f.Refuse(executor.Cmd{Args: []any{"INFO"}}, "NOPERM this user has no permissions to run the 'info' command")
	got := f.DeniedSince(0)
	if len(got) != 1 || got[0].Full() != "INFO" || !got[0].Denied() {
		t.Fatalf("DeniedSince(0) = %v, want the one INFO record", got)
	}
	if again := f.DeniedSince(got[0].Seq); len(again) != 0 {
		t.Errorf("DeniedSince(seq) = %v, want none", again)
	}
	for _, r := range f.Records() {
		if r.Refused() && r.Denied() {
			t.Error("a refused record is marked denied")
		}
	}
}
