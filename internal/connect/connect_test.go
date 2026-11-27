package connect_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/VictorArsjad/tardis/internal/config"
	"github.com/VictorArsjad/tardis/internal/connect"
	"github.com/VictorArsjad/tardis/internal/executor"
	_ "github.com/VictorArsjad/tardis/internal/testkit"
)

// serve starts a tiny RESP2 server. With a non-empty password it demands AUTH
// and, worst case for the redaction tests, echoes the password it was given in
// its WRONGPASS reply. It returns the host:port.
func serve(t *testing.T, password string) string {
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
			go handle(c, password)
		}
	}()
	return ln.Addr().String()
}

func handle(c net.Conn, password string) {
	defer c.Close()
	r := bufio.NewReader(c)
	authed := password == ""
	for {
		args, err := readCommand(r)
		if err != nil {
			return
		}
		name := strings.ToUpper(args[0])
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
		out = append(out, r.Display)
	}
	return out
}

func TestCONN5_PasswordAuthConnects(t *testing.T) {
	cfg := cfgFor(t, serve(t, "s3cret"))
	cfg.Password = "s3cret"
	ex, err := connect.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ex.Close()
	if recs := ex.Records(); len(recs) == 0 || recs[0].Display != "PING" || !recs[0].OK {
		t.Errorf("records = %v", displays(recs))
	}
}

func TestAC1_SelectedDatabaseIsInTheTrace(t *testing.T) {
	cfg := cfgFor(t, serve(t, ""))
	cfg.DB = 2
	ex, err := connect.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ex.Close()
	got := displays(ex.Records())
	if len(got) != 2 || got[0] != "PING" || got[1] != "SELECT 2" {
		t.Errorf("trace = %v, want [PING SELECT 2]", got)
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
	}{
		{"refused", refused(), nil, "connection refused"},
		{"timeout", silent(), nil, "timed out"},
		{"wrong password", serve(t, "right"), func(c *config.Config) { c.Password = "wrong" }, "authentication failed"},
		{"password required", serve(t, "right"), nil, "authentication failed"},
		{"tls to a plain server", serve(t, ""), func(c *config.Config) { c.TLS = true }, "TLS"},
		{"missing cacert file", serve(t, ""), func(c *config.Config) { c.TLS = true; c.CACert = "/nonexistent/ca.pem" }, "--cacert"},
		{"db out of range", serve(t, ""), func(c *config.Config) { c.DB = 99 }, "DB index"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := cfgFor(t, tt.addr)
			if tt.mod != nil {
				tt.mod(&cfg)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
			defer cancel()
			_, err := connect.Dial(ctx, cfg)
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
			if !strings.Contains(msg, tt.addr) && tt.name != "missing cacert file" {
				t.Errorf("error = %q, should name %s", msg, tt.addr)
			}
		})
	}
}

// NFR-12, CMD-6: the password is absent from every record and from the error,
// even when the server echoes it back.
func TestNFR12_PasswordAbsentFromRecordsAndError(t *testing.T) {
	const pw = "hunter2-very-secret"
	cfg := cfgFor(t, serve(t, "different"))
	cfg.Password = pw
	cfg.User = "alice"
	ex, err := connect.Dial(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected authentication to fail")
	}
	if strings.Contains(err.Error(), pw) {
		t.Errorf("error leaks the password: %v", err)
	}
	if !strings.Contains(err.Error(), "WRONGPASS") {
		t.Errorf("error should still say what the server said: %v", err)
	}
	if ex == nil {
		t.Fatal("Dial must return the executor with the failed attempt's records")
	}
	defer ex.Close()
	recs := ex.Records()
	if len(recs) == 0 {
		t.Fatal("no records to check")
	}
	for _, r := range recs {
		if strings.Contains(r.Display, pw) || strings.Contains(r.Err, pw) {
			t.Errorf("record leaks the password: %+v", r)
		}
	}
}
