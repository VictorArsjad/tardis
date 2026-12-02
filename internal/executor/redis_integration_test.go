//go:build integration

package executor_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"os"
	"strings"
	"testing"

	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// M0: the walking skeleton's PING works against every matrix image.
func TestM0_PingAgainstServer(t *testing.T) {
	addr := testkit.Server(t, testkit.EnvRedis)
	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	defer ex.Close()
	testkit.Guard(t, ex)

	res := ex.Do(context.Background(), executor.Cmd{Args: []any{"PING"}})
	if res.Err != nil || res.Value != "PONG" {
		t.Fatalf("PING = %v, %v", res.Value, res.Err)
	}
	if !res.Record.OK || res.Record.Display() != "PING" {
		t.Errorf("record = %+v", res.Record)
	}
}

// The TLS test server from test/compose.yaml answers PING over TLS.
func TestM0_PingOverTLS(t *testing.T) {
	addr := testkit.Server(t, testkit.EnvRedisTLS)
	caPath := testkit.Server(t, testkit.EnvRedisTLSCA)
	pem, err := os.ReadFile(caPath)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	ex := executor.NewRedis(redis.NewClient(&redis.Options{
		Addr:      addr,
		TLSConfig: &tls.Config{RootCAs: pool, ServerName: "localhost"},
	}))
	defer ex.Close()
	testkit.Guard(t, ex)

	if res := ex.Do(context.Background(), executor.Cmd{Args: []any{"PING"}}); res.Err != nil || res.Value != "PONG" {
		t.Fatalf("PING = %v, %v", res.Value, res.Err)
	}
}

// The cluster-mode node reports cluster_enabled:1 (used for the "not supported" check).
func TestM0_ClusterNodeReportsClusterMode(t *testing.T) {
	addr := testkit.Server(t, testkit.EnvRedisCluster)
	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	defer ex.Close()
	testkit.Guard(t, ex)

	res := ex.Do(context.Background(), executor.Cmd{Args: []any{"INFO", "cluster"}})
	if s, _ := res.Value.(string); res.Err != nil || !strings.Contains(s, "cluster_enabled:1") {
		t.Fatalf("INFO cluster = %v, %v", res.Value, res.Err)
	}
}
