package executor_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/executor"
)

func dialErr(inner error) error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: inner}
}

// One function decides what a failed call means for the UI (NFR-15, NFR-17).
func TestNFR17_ClassifyTable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want executor.Fault
	}{
		{"nil", nil, executor.FaultNone},
		{"server error", errors.New("ERR unknown command 'FOO'"), executor.FaultNone},
		{"WRONGTYPE", errors.New("WRONGTYPE Operation against a key holding the wrong kind of value"), executor.FaultNone},
		{"EOF", io.EOF, executor.FaultNetwork},
		{"unexpected EOF", io.ErrUnexpectedEOF, executor.FaultNetwork},
		{"wrapped EOF", fmt.Errorf("SCAN failed: %w", io.EOF), executor.FaultNetwork},
		{"ECONNREFUSED", dialErr(os.NewSyscallError("connect", syscall.ECONNREFUSED)), executor.FaultNetwork},
		{"ECONNRESET", &net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, executor.FaultNetwork},
		{"EPIPE", &net.OpError{Op: "write", Err: os.NewSyscallError("write", syscall.EPIPE)}, executor.FaultNetwork},
		{"closed conn", net.ErrClosed, executor.FaultNetwork},
		{"dial i/o timeout", dialErr(os.ErrDeadlineExceeded), executor.FaultNetwork},
		{"text: connection refused", errors.New("dial tcp 127.0.0.1:6379: connect: connection refused"), executor.FaultNetwork},
		{"text: connection reset", errors.New("read tcp 1.2.3.4:5->6.7.8.9:6379: read: connection reset by peer"), executor.FaultNetwork},
		{"text: bare EOF", errors.New("EOF"), executor.FaultNetwork},
		{"text: broken pipe", errors.New("write: broken pipe"), executor.FaultNetwork},
		{"text: dial i/o timeout", errors.New("dial tcp 10.0.0.1:6379: i/o timeout"), executor.FaultNetwork},
		{"deadline exceeded", context.DeadlineExceeded, executor.FaultTimeout},
		{"wrapped deadline", fmt.Errorf("INFO: %w", context.DeadlineExceeded), executor.FaultTimeout},
		{"read i/o timeout", &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}, executor.FaultTimeout},
		{"text: deadline", errors.New("context deadline exceeded"), executor.FaultTimeout},
		{"pool timeout is a timeout", redis.ErrPoolTimeout, executor.FaultTimeout},
		{"text: pool timeout", errors.New("redis: connection pool timeout"), executor.FaultTimeout},
		{"client closed is ignored", redis.ErrClosed, executor.FaultNone},
		{"text: client closed is ignored", errors.New("redis: client is closed"), executor.FaultNone},
		{"canceled is not a fault", context.Canceled, executor.FaultNone},
		{"a key called EOF in a server error", errors.New("ERR no such key EOFX"), executor.FaultNone},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := executor.Classify(tc.err); got != tc.want {
				t.Errorf("Classify(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestNFR17_RecordsCarryTheFault(t *testing.T) {
	f := executor.NewFake(t)
	f.Script("GET", executor.Reply{Err: io.EOF}, 0)
	f.Script("SET", executor.Reply{Err: context.DeadlineExceeded}, 0)
	f.Script("PING", executor.Reply{Value: "PONG"}, 0)
	f.Script("FOO", executor.Reply{Err: errors.New("ERR unknown command")}, 0)
	ctx := context.Background()
	get := f.Do(ctx, executor.Cmd{Args: []any{"GET", "k"}})
	f.Do(ctx, executor.Cmd{Args: []any{"PING"}})
	f.Do(ctx, executor.Cmd{Args: []any{"FOO"}})
	set := f.Do(ctx, executor.Cmd{Args: []any{"SET", "k", "v"}})
	if get.Record.Fault() != executor.FaultNetwork || set.Record.Fault() != executor.FaultTimeout {
		t.Errorf("faults = %v, %v", get.Record.Fault(), set.Record.Fault())
	}
	got := f.FaultsSince(0)
	if len(got) != 2 || got[0].Seq != get.Record.Seq || got[1].Seq != set.Record.Seq {
		t.Fatalf("FaultsSince(0) = %+v", got)
	}
	if got := f.FaultsSince(get.Record.Seq); len(got) != 1 || got[0].Seq != set.Record.Seq {
		t.Errorf("FaultsSince(%d) = %+v", get.Record.Seq, got)
	}
	if got := f.FaultsSince(set.Record.Seq); len(got) != 0 {
		t.Errorf("nothing newer, got %+v", got)
	}
}
