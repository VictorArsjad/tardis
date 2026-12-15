package connection_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VictorArsjad/tardis/internal/config"
	"github.com/VictorArsjad/tardis/internal/connection"
	"github.com/VictorArsjad/tardis/internal/executor"
	_ "github.com/VictorArsjad/tardis/internal/testkit"
)

// serve starts a tiny RESP2 server. With a non-empty password it demands AUTH
// and, worst case for the redaction tests, echoes the password it was given in
// its WRONGPASS reply. It returns the host:port.
func serve(t *testing.T, password string) string {
	return serveNode(t, &node{password: password})
}

// node configures the fake server and keeps the commands it was sent.
type node struct {
	password string
	// info is the INFO reply body; "" leaves INFO unknown, as on a server that hides it.
	info string
	// errs maps a command name to the error text it is answered with (a
	// cluster node answers MOVED, or refuses SELECT).
	errs map[string]string
	mu   sync.Mutex
	cmds []string
}

// received is every command so far, as "NAME arg…" (the password included),
// without go-redis's own handshake (HELLO and CLIENT SETINFO).
func (n *node) received() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	for _, c := range n.cmds {
		if name := strings.ToUpper(strings.Fields(c)[0]); name != "HELLO" && name != "CLIENT" {
			out = append(out, c)
		}
	}
	return out
}

func serveNode(t *testing.T, n *node) string {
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
			go handle(c, n)
		}
	}()
	return ln.Addr().String()
}

func handle(c net.Conn, n *node) {
	defer c.Close()
	password := n.password
	r := bufio.NewReader(c)
	authed := password == ""
	for {
		args, err := readCommand(r)
		if err != nil {
			return
		}
		name := strings.ToUpper(args[0])
		n.mu.Lock()
		n.cmds = append(n.cmds, strings.Join(args, " "))
		n.mu.Unlock()
		if e, ok := n.errs[name]; ok {
			fmt.Fprintf(c, "-%s\r\n", e)
			continue
		}
		switch {
		case name == "HELLO":
			fmt.Fprint(c, "-ERR unknown command 'HELLO', with args beginning with: \r\n")
		case name == "AUTH":
			got := args[len(args)-1]
			switch {
			case password == "":
				fmt.Fprint(c, "-ERR AUTH <password> called without any password configured for the default user.\r\n")
			case got == password:
				authed = true
				fmt.Fprint(c, "+OK\r\n")
			default:
				fmt.Fprintf(c, "-WRONGPASS invalid username-password pair (got %s)\r\n", got)
			}
		case !authed:
			fmt.Fprint(c, "-NOAUTH Authentication required.\r\n")
		case name == "PING":
			fmt.Fprint(c, "+PONG\r\n")
		case name == "INFO" && n.info != "":
			fmt.Fprintf(c, "$%d\r\n%s\r\n", len(n.info), n.info)
		case name == "SELECT" && len(args) == 2:
			if n, _ := strconv.Atoi(args[1]); n > 15 {
				fmt.Fprint(c, "-ERR DB index is out of range\r\n")
			} else {
				fmt.Fprint(c, "+OK\r\n")
			}
		case name == "CLIENT":
			fmt.Fprint(c, "+OK\r\n")
		default:
			fmt.Fprint(c, "-ERR unknown command\r\n")
		}
	}
}

func readCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "*") {
		return nil, io.ErrUnexpectedEOF
	}
	n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		l, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, _ := strconv.Atoi(strings.TrimSpace(l[1:]))
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func cfgFor(t *testing.T, addr string) config.Config {
	t.Helper()
	host, port, _ := net.SplitHostPort(addr)
	p, _ := strconv.Atoi(port)
	return config.Config{Host: host, Port: p}
}

func displays(recs []executor.Record) []string {
	var out []string
	for _, r := range recs {
		out = append(out, r.Display())
	}
	return out
}

func TestCONN5_PasswordAuthConnects(t *testing.T) {
	cfg := cfgFor(t, serve(t, "s3cret"))
	cfg.Password = "s3cret"
	ex, err := connection.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ex.Close()
	if recs := ex.Records(); len(recs) == 0 || recs[0].Display() != "PING" || !recs[0].OK() {
		t.Errorf("records = %v", displays(recs))
	}
}

func TestAC1_SelectedDatabaseIsInTheTrace(t *testing.T) {
	cfg := cfgFor(t, serve(t, ""))
	cfg.DB = 2
	ex, err := connection.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ex.Close()
	got := displays(ex.Records())
	if len(got) != 3 || got[0] != "PING" || got[1] != "INFO cluster" || got[2] != "SELECT 2" {
		t.Errorf("trace = %v, want [PING INFO cluster SELECT 2]", got)
	}
	for _, r := range ex.Records() {
		if !r.Auto {
			t.Errorf("connect-time record should be Auto: %+v", r)
		}
	}
}

func TestCONN9_FailuresAreOneLinerNamingTheCause(t *testing.T) {
	refused := func() string {
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		addr := ln.Addr().String()
		ln.Close()
		return addr
	}
	silent := func() string { // accepts, never answers
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				t.Cleanup(func() { c.Close() })
			}
		}()
		return ln.Addr().String()
	}
	tests := []struct {
		name string
		addr string
		mod  func(*config.Config)
		want string
		// namesAddr: the message must name the address (false when the failure
		// is before any connection, like an unreadable --cacert file).
		namesAddr bool
	}{
		{"refused", refused(), nil, "connection refused", true},
		{"timeout", silent(), nil, "timed out", true},
		{"wrong password", serve(t, "right"), func(c *config.Config) { c.Password = "wrong" }, "authentication failed", true},
		{"password required", serve(t, "right"), nil, "authentication failed", true},
		{"tls to a plain server", serve(t, ""), func(c *config.Config) { c.TLS = true }, "TLS", true},
		{"missing cacert file", serve(t, ""), func(c *config.Config) { c.TLS = true; c.CACert = "/nonexistent/ca.pem" }, "--cacert", false},
		{"db out of range", serve(t, ""), func(c *config.Config) { c.DB = 99 }, "DB index", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := cfgFor(t, tt.addr)
			if tt.mod != nil {
				tt.mod(&cfg)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
			defer cancel()
			_, err := connection.Dial(ctx, cfg)
			if err == nil {
				t.Fatal("expected an error")
			}
			msg := err.Error()
			if strings.ContainsAny(msg, "\r\n") {
				t.Errorf("not one line: %q", msg)
			}
			if !strings.Contains(msg, tt.want) {
				t.Errorf("error = %q, want it to contain %q", msg, tt.want)
			}
			if tt.namesAddr && !strings.Contains(msg, tt.addr) {
				t.Errorf("error = %q, should name %s", msg, tt.addr)
			}
		})
	}
}

// NFR-12: the password is absent from the error even when the server echoes
// it back. (Record redaction is covered in the executor tests.)
func TestNFR12_PasswordAbsentFromError(t *testing.T) {
	const pw = "hunter2-very-secret"
	cfg := cfgFor(t, serve(t, "different"))
	cfg.Password = pw
	cfg.User = "alice"
	_, err := connection.Dial(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected authentication to fail")
	}
	if strings.Contains(err.Error(), pw) {
		t.Errorf("error leaks the password: %v", err)
	}
	if !strings.Contains(err.Error(), "WRONGPASS") {
		t.Errorf("error should still say what the server said: %v", err)
	}
}

// CONN-8, A7: a cluster node is refused at connect; no SCAN and no SELECT are sent.
func TestCONN8_ClusterEnabledIsDetected(t *testing.T) {
	n := &node{info: "# Cluster\r\ncluster_enabled:1\r\n"}
	_, err := connection.Dial(context.Background(), cfgFor(t, serveNode(t, n)))
	if !errors.Is(err, connection.ErrCluster) {
		t.Fatalf("err = %v, want connection.ErrCluster", err)
	}
	if got := strings.Join(n.received(), "|"); got != "PING|INFO cluster" {
		t.Errorf("commands sent = %q, want PING and INFO cluster only (no SCAN)", got)
	}
}

// A cluster refuses SELECT n for n != 0. The pool's own SELECT is what reaches
// the node first, so the refusal must read as a cluster, not a failed connect.
func TestCONN8_SelectRefusedInClusterModeIsCluster(t *testing.T) {
	n := &node{errs: map[string]string{"SELECT": "ERR SELECT is not allowed in cluster mode"}}
	cfg := cfgFor(t, serveNode(t, n))
	cfg.DB = 2
	_, err := connection.Dial(context.Background(), cfg)
	if !errors.Is(err, connection.ErrCluster) {
		t.Errorf("err = %v, want connection.ErrCluster", err)
	}
}

func TestCONN8_ClusterEnabledZeroConnects(t *testing.T) {
	n := &node{info: "# Cluster\r\ncluster_enabled:0\r\n"}
	ex, err := connection.Dial(context.Background(), cfgFor(t, serveNode(t, n)))
	if err != nil {
		t.Fatal(err)
	}
	ex.Close()
}

// CONN-8 fallback: a MOVED reply during connect (PING or INFO) is a cluster too.
func TestCONN8_MovedReplyIsCluster(t *testing.T) {
	for _, cmd := range []string{"PING", "INFO"} {
		t.Run(cmd, func(t *testing.T) {
			n := &node{errs: map[string]string{cmd: "MOVED 3999 127.0.0.1:7001"}}
			_, err := connection.Dial(context.Background(), cfgFor(t, serveNode(t, n)))
			if !errors.Is(err, connection.ErrCluster) {
				t.Errorf("err = %v, want connection.ErrCluster", err)
			}
		})
	}
}

// A7: a server that hides INFO (some managed services) still connects.
func TestCONN8_HiddenInfoStillConnects(t *testing.T) {
	ex, err := connection.Dial(context.Background(), cfgFor(t, serve(t, "")))
	if err != nil {
		t.Fatal(err)
	}
	ex.Close()
}

// VIEW-7: go-redis speaks RESP3 unless told otherwise, and then a sorted set's
// scores arrive as doubles (1e20 as 100000000000000000000). RESP2 is what
// redis-cli speaks by default: every reply is the server's own text.
func TestVIEW7_TheConnectionSpeaksRESP2(t *testing.T) {
	opts, err := connection.Options(config.Config{Host: "h", Port: 6379})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Protocol != 2 {
		t.Errorf("Protocol = %d, want 2", opts.Protocol)
	}
}

// CAP-1, N5: INFO refused with NOPERM (an ACL, not an unknown command) at
// connect still connects, and the refusal is in the trace for the registry.
func TestCAP1_NopermInfoStillConnects(t *testing.T) {
	n := &node{errs: map[string]string{"INFO": "NOPERM this user has no permissions to run the 'info' command"}}
	cfg := cfgFor(t, serveNode(t, n))
	cfg.DB = 3
	ex, err := connection.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatalf("a user without INFO must connect: %v", err)
	}
	defer ex.Close()
	got := ex.DeniedSince(0)
	if len(got) != 1 || got[0].Display() != "INFO cluster" {
		t.Errorf("denied records = %v", got)
	}
}
