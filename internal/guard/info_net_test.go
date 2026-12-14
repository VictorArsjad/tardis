package guard_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/guard"
)

// COMMAND INFO as a RESP2 server writes it (the bytes are those of Redis 7.4
// for `COMMAND INFO set`, shortened: a real reply has the same types in the same
// places), read by go-redis v9.23 with Protocol 2, the connection tardis dials.
// The point is the Go types ParseInfo gets: status replies as string, integers
// as int64, arrays as []any, a nil element as nil.
const (
	respSet = "*1\r\n*10\r\n$3\r\nset\r\n:-3\r\n*3\r\n+write\r\n+denyoom\r\n+movablekeys\r\n:1\r\n:1\r\n:1\r\n" +
		"*3\r\n+@write\r\n+@string\r\n+@slow\r\n*0\r\n*1\r\n*1\r\n$3\r\nfoo\r\n*0\r\n"
	respGet     = "*1\r\n*10\r\n$3\r\nget\r\n:2\r\n*2\r\n+readonly\r\n+fast\r\n:1\r\n:1\r\n:1\r\n*0\r\n*0\r\n*0\r\n*0\r\n"
	respUnknown = "*1\r\n$-1\r\n"
	respBlpop   = "*1\r\n*10\r\n$5\r\nblpop\r\n:-3\r\n*3\r\n+write\r\n+blocking\r\n+noscript\r\n:1\r\n:-2\r\n:1\r\n*0\r\n*0\r\n*0\r\n*0\r\n"
	// A container: no flags of its own, subcommands with theirs.
	respXgroup = "*1\r\n*10\r\n$6\r\nxgroup\r\n:-2\r\n*0\r\n:0\r\n:0\r\n:0\r\n*0\r\n*0\r\n*0\r\n" +
		"*2\r\n" +
		"*10\r\n$13\r\nxgroup|create\r\n:-5\r\n*2\r\n+write\r\n+denyoom\r\n:2\r\n:2\r\n:1\r\n*0\r\n*0\r\n*0\r\n*0\r\n" +
		"*10\r\n$11\r\nxgroup|help\r\n:2\r\n*2\r\n+loading\r\n+stale\r\n:0\r\n:0\r\n:0\r\n*0\r\n*0\r\n*0\r\n*0\r\n"
)

// fakeRESP2 serves canned replies by `COMMAND INFO <name>`, +OK to the rest.
func fakeRESP2(t *testing.T, replies map[string]string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					args, err := readCommand(r)
					if err != nil {
						return
					}
					out := "+OK\r\n"
					if strings.EqualFold(args[0], "HELLO") { // go-redis opens with HELLO 2
						out = "*4\r\n$6\r\nserver\r\n$5\r\nredis\r\n$5\r\nproto\r\n:2\r\n"
					}
					if len(args) == 3 && strings.EqualFold(args[0], "COMMAND") {
						if v, ok := replies[strings.ToLower(args[2])]; ok {
							out = v
						}
					}
					io.WriteString(c, out)
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func readCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("not an array: %q %v", line, err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
	out := make([]string, n)
	for i := range out {
		l, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, _ := strconv.Atoi(strings.TrimSpace(l[1:]))
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		out[i] = string(buf[:size])
	}
	return out, nil
}

func TestRAW8_ParseInfoReadsWhatGoRedisReturnsOverRESP2(t *testing.T) {
	addr := fakeRESP2(t, map[string]string{"set": respSet, "get": respGet, "nope": respUnknown, "blpop": respBlpop, "xgroup": respXgroup})
	c := redis.NewClient(&redis.Options{Addr: addr, Protocol: 2, DisableIdentity: true})
	t.Cleanup(func() { c.Close() })
	info := func(name string) (guard.Info, any) {
		v, err := c.Do(context.Background(), "COMMAND", "INFO", name).Result()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return guard.ParseInfo(v), v
	}
	// The real types, written down so a client upgrade that changes them fails here.
	_, raw := info("set")
	entry := raw.([]any)[0].([]any)
	if _, ok := entry[0].(string); !ok {
		t.Errorf("name is %T", entry[0])
	}
	if _, ok := entry[1].(int64); !ok {
		t.Errorf("arity is %T", entry[1])
	}
	flags, ok := entry[2].([]any)
	if !ok {
		t.Fatalf("flags are %T", entry[2])
	}
	if s, ok := flags[0].(string); !ok || s != "write" {
		t.Errorf("a flag is %T %v", flags[0], flags[0])
	}
	for name, want := range map[string]guard.Info{
		"set":   {State: guard.InfoOK, Write: true},
		"get":   {State: guard.InfoOK},
		"nope":  {State: guard.InfoUnknown},
		"blpop": {State: guard.InfoOK, Write: true, Blocking: true},
	} {
		got, _ := info(name)
		if got.State != want.State || got.Write != want.Write || got.Blocking != want.Blocking {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	got, _ := info("xgroup")
	if got.State != guard.InfoOK || got.Write || !got.Subs["create"] || got.Subs["help"] || len(got.Subs) != 2 {
		t.Errorf("xgroup: %+v", got)
	}
}
