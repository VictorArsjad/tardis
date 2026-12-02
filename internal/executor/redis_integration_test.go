//go:build integration

package executor_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"os"
	"strings"
	"sync"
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

// CONN-6: go-redis pools connections, so a bare SELECT would reach one of them
// only. After Select every call, on whichever connection, sees the new database.
func TestCONN6_SelectReachesEveryPooledConnection(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedis)
	const target = 12 // a database nothing else in the suite uses
	raw := redis.NewClient(&redis.Options{Addr: addr, DB: target})
	defer raw.Close()
	if err := raw.FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.FlushDB(ctx) })
	if err := raw.Set(ctx, "only-here", "v", 0).Err(); err != nil {
		t.Fatal(err)
	}

	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	defer ex.Close()
	testkit.Guard(t, ex)
	dbsizes := func() []any {
		var wg sync.WaitGroup
		out := make([]any, 16)
		for i := range out { // concurrent, so several pooled connections are used
			wg.Add(1)
			go func() {
				defer wg.Done()
				res := ex.Do(ctx, executor.Cmd{Args: []any{"DBSIZE"}})
				out[i] = res.Value
				if res.Err != nil {
					out[i] = res.Err
				}
			}()
		}
		wg.Wait()
		return out
	}
	for _, v := range dbsizes() { // warm the pool on database 0
		if v == int64(1) {
			t.Fatalf("database 0 holds %v keys, the test needs it not to hold exactly 1", v)
		}
	}

	if res := ex.Select(ctx, target); res.Err != nil || res.Record.Display() != "SELECT 12" || res.Record.Auto {
		t.Fatalf("Select = %v, record %+v", res.Err, res.Record)
	}
	for i, v := range dbsizes() {
		if v != int64(1) {
			t.Errorf("call %d after SELECT saw DBSIZE %v, want 1", i, v)
		}
	}

	// A refused SELECT leaves the database as it was.
	if res := ex.Select(ctx, 9999); res.Err == nil {
		t.Fatal("SELECT 9999 should fail")
	}
	for i, v := range dbsizes() {
		if v != int64(1) {
			t.Errorf("call %d after the refused SELECT saw DBSIZE %v, want 1", i, v)
		}
	}
}
