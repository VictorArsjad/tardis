package executor

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"syscall"

	"github.com/redis/go-redis/v9"
)

// Fault is a way a call can fail that the UI reacts to, other than by
// showing Redis's own error text.
type Fault int

const (
	FaultNone    Fault = iota // no fault: success, or an error Redis itself replied with
	FaultTimeout              // the call was slower than the timeout (NFR-15)
	FaultNetwork              // the connection is gone or cannot be made (NFR-17)
)

func (f Fault) String() string {
	switch f {
	case FaultTimeout:
		return "timeout"
	case FaultNetwork:
		return "network"
	}
	return "none"
}

// redisError is go-redis's marker for an error that Redis replied with.
type redisError interface{ RedisError() }

// Classify is the one place that decides what a failed call means: a network
// error (connection refused/reset/closed, EOF, a dial timeout), a timeout (the
// call's deadline, or a read timeout on a live connection), or neither.
// Network wins over timeout: a dial that timed out is a connection problem.
func Classify(err error) Fault {
	if err == nil {
		return FaultNone
	}
	var re redisError
	if errors.As(err, &re) {
		return FaultNone
	}
	if errors.Is(err, redis.ErrClosed) { // our own Close (a retired client, a quit): not a fault
		return FaultNone
	}
	if errors.Is(err, redis.ErrPoolTimeout) { // every pooled connection busy for too long
		return FaultTimeout
	}
	var op *net.OpError
	isOp := errors.As(err, &op)
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed),
		errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ECONNABORTED),
		errors.Is(err, syscall.EPIPE), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH),
		errors.Is(err, syscall.ENETDOWN), errors.Is(err, syscall.EHOSTDOWN):
		return FaultNetwork
	case isOp && op.Op == "dial":
		return FaultNetwork
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return FaultTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return FaultTimeout
	}
	return classifyText(err.Error())
}

// classifyText is the last resort of Classify, for an error that carries only
// its text (a scripted fake error, an error wrapped as a string). It is never
// used to filter what the user reads: a key can be called "connection reset".
func classifyText(s string) Fault {
	switch {
	case s == "EOF", strings.HasSuffix(s, ": EOF"), strings.HasSuffix(s, "unexpected EOF"),
		strings.Contains(s, "connection refused"), strings.Contains(s, "connection reset"),
		strings.Contains(s, "broken pipe"), strings.Contains(s, "use of closed network connection"),
		strings.Contains(s, "no route to host"), strings.Contains(s, "network is unreachable"),
		strings.Contains(s, "connection aborted"),
		strings.Contains(s, "dial ") && strings.Contains(s, "i/o timeout"):
		return FaultNetwork
	case strings.Contains(s, "context deadline exceeded"), strings.Contains(s, "connection pool timeout"), strings.HasSuffix(s, "i/o timeout"):
		return FaultTimeout
	}
	return FaultNone
}

// maxFaults bounds the fault log: the UI reads it after every message, so it
// only ever holds what has happened since the last one.
const maxFaults = 64
