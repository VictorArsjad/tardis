package executor_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// realRedis is the real executor against addr, with the options main uses.
func realRedis(t *testing.T, addr string) *executor.Redis {
	t.Helper()
	c := redis.NewClient(&redis.Options{Addr: addr, DialerRetries: 1, MaxRetries: -1, ContextTimeoutEnabled: true, Protocol: 2})
	r := executor.NewRedis(c)
	t.Cleanup(func() { r.Close() })
	return r
}

// The classifier is checked against the errors go-redis really returns, not
// only against hand-built ones. Local listeners only: never the shared server.
func TestNFR17_RealConnectionRefusedIsANetworkFault(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close() // nothing listens there now
	res := realRedis(t, addr).Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
	if res.Record.Fault() != executor.FaultNetwork {
		t.Errorf("fault = %v for %v", res.Record.Fault(), res.Err)
	}
}

func TestNFR17_RealServerThatHangsUpIsANetworkFault(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	res := realRedis(t, l.Addr().String()).Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
	if res.Record.Fault() != executor.FaultNetwork {
		t.Errorf("fault = %v for %v", res.Record.Fault(), res.Err)
	}
}

func TestNFR15_RealCallPastTheTimeoutIsATimeoutFault(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() { // accepts and never answers
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	r := realRedis(t, l.Addr().String())
	r.SetTimeout(150 * time.Millisecond)
	start := time.Now()
	res := r.Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
	if res.Record.Fault() != executor.FaultTimeout {
		t.Errorf("fault = %v for %v", res.Record.Fault(), res.Err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v: the timeout did not bound the call", time.Since(start))
	}
}
