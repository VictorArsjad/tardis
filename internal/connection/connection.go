// Package connection turns a resolved config into a live executor and checks the
// connection before the UI starts (PRD CONN-2, CONN-5, CONN-9).
package connection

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

// ErrCluster means the node is part of a Redis Cluster (CONN-8, ADR-0002). Dial
// returns it bare, with no executor, so the caller tests it with errors.Is.
var ErrCluster = errors.New("redis cluster node: cluster is not supported in v1")

// Options builds the go-redis options for cfg. DB goes in the options so every
// pooled connection selects it, not only the first.
func Options(cfg config.Config) (*redis.Options, error) {
	opts := &redis.Options{
		Addr:     cfg.Addr(),
		Username: cfg.User,
		Password: cfg.Password,
		DB:       cfg.DB,
		// RESP2, as redis-cli speaks by default: replies are the server's own
		// text. Over RESP3 go-redis turns a sorted set's scores into doubles
		// (1e20 would read back as 100000000000000000000), and a raw command's
		// reply would not look as it does in redis-cli. It also skips the HELLO
		// handshake.
		Protocol: 2,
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
// closed and nil is returned.
func Dial(ctx context.Context, cfg config.Config) (*executor.Redis, error) {
	opts, err := Options(cfg)
	if err != nil {
		return nil, err
	}
	ex := executor.NewRedis(redis.NewClient(opts))
	ex.SetSecret(cfg.Password)
	if res := ex.Do(ctx, executor.Cmd{Args: []any{"PING"}, Auto: true}); res.Err != nil {
		return nil, fail(ex, cfg, res)
	}
	// CONN-8, A7: a cluster node is refused before SELECT, which it does not
	// take. A server that hides INFO (some managed services) is not refused for
	// it; only a failed connection is, and a MOVED reply is a cluster too.
	info := ex.Do(ctx, executor.Cmd{Args: []any{"INFO", "cluster"}, Auto: true})
	if isMoved(info) || clusterEnabled(info) {
		ex.Close()
		return nil, ErrCluster
	}
	if info.Err != nil && !serverReplied(info.Err) {
		return nil, fail(ex, cfg, info)
	}
	if cfg.DB != 0 {
		if res := ex.Do(ctx, executor.Cmd{Args: []any{"SELECT", cfg.DB}, Auto: true}); res.Err != nil {
			return nil, fail(ex, cfg, res)
		}
	}
	return ex, nil
}

// fail closes ex and returns the one-line error for a failed connect command.
// A cluster's refusal (MOVED, or SELECT n in cluster mode) is ErrCluster.
func fail(ex *executor.Redis, cfg config.Config, res executor.Result) error {
	ex.Close()
	if isMoved(res) || strings.Contains(res.Record.Err(), "not allowed in cluster mode") {
		return ErrCluster
	}
	return fmt.Errorf("cannot connect to %s: %s", cfg.Addr(), describe(res, cfg.TLS))
}

// isMoved reports a MOVED reply: Redis Cluster's answer to a key or command it
// does not own.
func isMoved(res executor.Result) bool {
	return strings.HasPrefix(res.Record.Err(), "MOVED ")
}

// clusterEnabled reads the reply of INFO cluster for cluster_enabled:1.
func clusterEnabled(res executor.Result) bool {
	s, _ := res.Value.(string)
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) == "cluster_enabled:1" {
			return true
		}
	}
	return false
}

// serverReplied is true when Redis answered with an error (an unknown command,
// a missing ACL permission), as opposed to the connection failing.
func serverReplied(err error) bool {
	var se redis.Error
	return errors.As(err, &se)
}

// describe names the cause (refused, timeout, auth, TLS) on a single line. It
// classifies on the reply error but quotes the record's text, which the
// executor has already redacted, so the password cannot appear.
func describe(res executor.Result, tlsOn bool) string {
	err, s := res.Err, res.Record.Err()
	var netErr net.Error
	switch {
	case strings.Contains(s, "tls:"), strings.Contains(s, "x509:"):
		s = "TLS handshake failed: " + s
	case tlsOn && (errors.Is(err, io.EOF) || strings.Contains(s, "connection reset")):
		s = "TLS handshake failed: the server closed the connection (does it speak TLS on this port?)"
	case isAuth(s):
		s = "authentication failed: " + s
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		s = "timed out"
	case strings.Contains(s, "connection refused"):
		s = "connection refused"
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
