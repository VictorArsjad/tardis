// Package connect turns a resolved config into a live executor and checks the
// connection before the UI starts (PRD CONN-2, CONN-5, CONN-9).
package connect

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/config"
	"github.com/VictorArsjad/tardis/internal/executor"
)

// Options builds the go-redis options for cfg. DB goes in the options so every
// pooled connection selects it, not only the first.
func Options(cfg config.Config) (*redis.Options, error) {
	opts := &redis.Options{
		Addr:     cfg.Addr(),
		Username: cfg.User,
		Password: cfg.Password,
		DB:       cfg.DB,
		// Fail fast: one dial attempt, so a refused connection is reported as
		// such instead of after retries (CONN-9). Reconnection with backoff
		// belongs to the resilience ticket, not to the first connect.
		DialerRetries: 1,
		MaxRetries:    -1,
		// Honour the caller's context deadline (the executor's 5 s timeout) on reads.
		ContextTimeoutEnabled: true,
	}
	if cfg.TLS {
		tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.Host, InsecureSkipVerify: cfg.Insecure} //nolint:gosec // --insecure is an explicit user choice
		if cfg.CACert != "" {
			pem, err := os.ReadFile(cfg.CACert)
			if err != nil {
				return nil, fmt.Errorf("cannot read --cacert file %s: %s", cfg.CACert, reason(err))
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("--cacert file %s holds no PEM certificate", cfg.CACert)
			}
			tc.RootCAs = pool
		}
		opts.TLSConfig = tc
	}
	return opts, nil
}

// Dial connects and proves the connection with PING, then, for a non-zero
// database, an explicit SELECT. Both go through the executor as Auto records,
// so the trace shows the selection. (go-redis also selects the database on
// every pooled connection through Options.DB; the extra SELECT makes it
// visible and reports an out-of-range index.)
//
// The password is registered with the executor, so no record shows it. The
// returned error is one line and never contains it. On error the executor is
// closed but still returned so its records can be inspected.
func Dial(ctx context.Context, cfg config.Config) (*executor.Redis, error) {
	opts, err := Options(cfg)
	if err != nil {
		return nil, err
	}
	redis.SetLogger(quiet{}) // go-redis logs to stderr, which would corrupt the UI
	ex := executor.NewRedis(redis.NewClient(opts))
	ex.SetSecret(cfg.Password)
	cmds := []executor.Cmd{{Args: []any{"PING"}, Auto: true}}
	if cfg.DB != 0 {
		cmds = append(cmds, executor.Cmd{Args: []any{"SELECT", cfg.DB}, Auto: true})
	}
	for _, c := range cmds {
		if res := ex.Do(ctx, c); res.Err != nil {
			ex.Close()
			return ex, &Error{Addr: cfg.Addr(), msg: describe(res.Err, cfg)}
		}
	}
	return ex, nil
}

// Error is a connection failure, formatted for one line on stderr.
type Error struct {
	Addr string
	msg  string
}

func (e *Error) Error() string { return "cannot connect to " + e.Addr + ": " + e.msg }

// describe names the cause (refused, timeout, auth, TLS) on a single line
// without the password.
func describe(err error, cfg config.Config) string {
	s := err.Error()
	var netErr net.Error
	var hostErr x509.HostnameError
	var unknownAuth x509.UnknownAuthorityError
	var certInvalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &hostErr), errors.As(err, &unknownAuth), errors.As(err, &certInvalid),
		strings.Contains(s, "tls:"), strings.Contains(s, "x509:"):
		s = "TLS handshake failed: " + s
	case cfg.TLS && (errors.Is(err, io.EOF) || strings.Contains(s, "connection reset")):
		s = "TLS handshake failed: the server closed the connection (does it speak TLS on this port?)"
	case isAuth(s):
		s = "authentication failed: " + s
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		s = "timed out"
	case strings.Contains(s, "connection refused"):
		s = "connection refused"
	}
	if cfg.Password != "" {
		s = strings.ReplaceAll(s, cfg.Password, "***")
	}
	return oneLine(s)
}

func isAuth(s string) bool {
	for _, p := range []string{"WRONGPASS", "NOAUTH", "NOPERM", "ERR AUTH", "ERR invalid password", "ERR Client sent AUTH"} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// reason is the short cause of a file error without the path repeated.
func reason(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// quiet drops go-redis's own log lines.
type quiet struct{}

func (quiet) Printf(context.Context, string, ...interface{}) {}
