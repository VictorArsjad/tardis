//go:build integration

package main

import (
	"net"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// started runs tardis and captures the executor and options the UI would get.
func started(t *testing.T, args []string, env map[string]string) (outcome, []string, string) {
	t.Helper()
	var displays []string
	var header string
	o := runWith(args, env, func(ex executor.Executor, opts app.Options) {
		for _, r := range ex.Records() {
			displays = append(displays, r.Display())
		}
		var m tea.Model = app.New(ex, opts)
		m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
		header = strings.Split(ansi.Strip(m.View().Content), "\n")[0]
	})
	return o, displays, header
}

func hostPort(t *testing.T, addr string) (string, string) {
	t.Helper()
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	return h, p
}

// AC-1: flags over TLS with a custom CA; the header shows db2 and SELECT 2 is in the trace.
func TestAC1_FlagsOverTLSWithCacertShowDB2(t *testing.T) {
	host, port := hostPort(t, testkit.Server(t, testkit.EnvRedisTLS))
	ca := testkit.Server(t, testkit.EnvRedisTLSCA)
	o, trace, header := started(t, []string{"-h", host, "-p", port, "-n", "2", "--tls", "--cacert", ca}, nil)
	if o.code != 0 || !o.started {
		t.Fatalf("code=%d stderr=%q", o.code, o.stderr)
	}
	if !strings.Contains(header, host+":"+port+" db2") {
		t.Errorf("header = %q", header)
	}
	if strings.Join(trace, "|") != "PING|INFO cluster|SELECT 2" {
		t.Errorf("trace = %v", trace)
	}
}

// AC-2: a rediss:// URL and REDIS_URL connect the same way; flags override them.
func TestAC2_URLAndREDIS_URLConnect(t *testing.T) {
	host, port := hostPort(t, testkit.Server(t, testkit.EnvRedisTLS))
	ca := testkit.Server(t, testkit.EnvRedisTLSCA)
	url := "rediss://" + host + ":" + port + "/1"

	o, _, header := started(t, []string{url, "--cacert", ca}, nil)
	if o.code != 0 || !strings.Contains(header, "db1") {
		t.Errorf("positional URL: code=%d stderr=%q header=%q", o.code, o.stderr, header)
	}
	o, _, header = started(t, []string{"--cacert", ca}, map[string]string{"REDIS_URL": url})
	if o.code != 0 || !strings.Contains(header, "db1") {
		t.Errorf("REDIS_URL: code=%d stderr=%q header=%q", o.code, o.stderr, header)
	}
	o, _, header = started(t, []string{"-n", "3", "--cacert", ca}, map[string]string{"REDIS_URL": url})
	if o.code != 0 || !strings.Contains(header, "db3") {
		t.Errorf("flag over REDIS_URL: code=%d stderr=%q header=%q", o.code, o.stderr, header)
	}
	// The positional URL wins over REDIS_URL even when REDIS_URL points nowhere.
	o, _, _ = started(t, []string{url, "--cacert", ca}, map[string]string{"REDIS_URL": "redis://127.0.0.1:1"})
	if o.code != 0 {
		t.Errorf("URL over REDIS_URL: code=%d stderr=%q", o.code, o.stderr)
	}
}

func TestAC2_PlainURLConnects(t *testing.T) {
	addr := testkit.Server(t, testkit.EnvRedis)
	o, _, header := started(t, []string{"redis://" + addr + "/2"}, nil)
	if o.code != 0 || !strings.Contains(header, addr+" db2") {
		t.Errorf("code=%d stderr=%q header=%q", o.code, o.stderr, header)
	}
}

// CONN-9 against real servers: TLS with an unknown CA, and a password sent to
// an ACL user the server does not have, both fail on one line before the UI starts.
func TestCONN9_RealServerFailures(t *testing.T) {
	host, port := hostPort(t, testkit.Server(t, testkit.EnvRedisTLS))
	o, _, _ := started(t, []string{"-h", host, "-p", port, "--tls"}, nil) // CA not trusted
	if o.code != 1 || o.started || !strings.Contains(o.stderr, "TLS handshake failed") || strings.Count(o.stderr, "\n") != 1 {
		t.Errorf("untrusted CA: %+v", o)
	}

	addr := testkit.Server(t, testkit.EnvRedis)
	h, p := hostPort(t, addr)
	// (The default user accepts any password when it has none, so use a missing user.)
	o, _, _ = started(t, nil, map[string]string{"REDIS_URL": "redis://nobody:s3cret@" + h + ":" + p})
	if o.code != 1 || o.started || !strings.Contains(o.stderr, "authentication failed") || strings.Contains(o.stderr, "s3cret") {
		t.Errorf("unknown ACL user: %+v", o)
	}
}

// AC-3 (CONN-8): a cluster-mode node gets the full-screen message and exit 1;
// the UI never starts, so no keyspace is loaded.
func TestAC3_ClusterNodeShowsMessageAndExitsOne(t *testing.T) {
	host, port := hostPort(t, testkit.Server(t, testkit.EnvRedisCluster))
	o := runWith([]string{"-h", host, "-p", port}, nil)
	if o.code != 1 || o.started || !o.screen || o.stderr != "" {
		t.Errorf("%+v", o)
	}
}

// AC-3: a standalone server is not a cluster and gets the normal UI.
func TestAC3_StandaloneServerIsNotACluster(t *testing.T) {
	addr := testkit.Server(t, testkit.EnvRedis)
	h, p := hostPort(t, addr)
	o, trace, _ := started(t, []string{"-h", h, "-p", p}, nil)
	if o.code != 0 || !o.started || o.screen || strings.Join(trace, "|") != "PING|INFO cluster" {
		t.Errorf("code=%d started=%v screen=%v trace=%v", o.code, o.started, o.screen, trace)
	}
}
