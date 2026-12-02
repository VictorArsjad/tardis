//go:build integration

package executor_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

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

// seedDB gives database db exactly n keys, through a raw client (never the
// executor under test) and removes them afterwards.
func seedDB(t *testing.T, addr string, db, n int) {
	t.Helper()
	ctx := context.Background()
	raw := redis.NewClient(&redis.Options{Addr: addr, DB: db})
	t.Cleanup(func() { raw.FlushDB(ctx); raw.Close() })
	if err := raw.FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if err := raw.Set(ctx, fmt.Sprint("k", i), "v", 0).Err(); err != nil {
			t.Fatal(err)
		}
	}
}

// Select is serialised: when concurrent Selects have all returned, the
// database in use is the one the last recorded SELECT asked for.
func TestCONN6_ConcurrentSelectsEndOnTheLastOne(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedis)
	for db := 1; db <= 5; db++ { // database k holds k keys, so DBSIZE names it
		seedDB(t, addr, 8+db, db)
	}
	for round := range 100 {
		ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
		testkit.Guard(t, ex)
		var wg sync.WaitGroup
		for db := 1; db <= 5; db++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if res := ex.Select(ctx, 8+db); res.Err != nil {
					t.Error(res.Err)
				}
			}()
		}
		wg.Wait()
		var last int
		for _, r := range ex.Records() {
			fmt.Sscanf(r.Display(), "SELECT %d", &last)
		}
		res := ex.Do(ctx, executor.Cmd{Args: []any{"DBSIZE"}})
		if want := int64(last - 8); res.Value != want {
			t.Fatalf("round %d: last SELECT was %d but DBSIZE = %v, want %d", round, last, res.Value, want)
		}
		ex.Close()
	}
}

// Calls running while Select swaps the client never fail, and Close leaves no
// retired client or timer behind. Run it with -race.
func TestCONN6_CallsSurviveConcurrentSelects(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedis)
	seedDB(t, addr, 9, 1)
	seedDB(t, addr, 10, 2)
	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	ex.SetTimeout(300 * time.Millisecond)
	testkit.Guard(t, ex)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if i%2 == 0 {
					if res := ex.Do(ctx, executor.Cmd{Args: []any{"DBSIZE"}}); res.Err != nil {
						t.Errorf("Do: %v", res.Err)
						return
					}
					continue
				}
				for _, res := range ex.Pipeline(ctx, []executor.Cmd{{Args: []any{"DBSIZE"}}, {Args: []any{"PING"}}}) {
					if res.Err != nil {
						t.Errorf("Pipeline: %v", res.Err)
						return
					}
				}
			}
		}()
	}
	for i := range 30 {
		if res := ex.Select(ctx, 9+i%2); res.Err != nil {
			t.Errorf("Select: %v", res.Err)
		}
	}
	close(stop)
	wg.Wait()
	if ex.Retired() == 0 {
		t.Error("replaced clients should be waiting for their timeout")
	}
	ex.Close()
	if n := ex.Retired(); n != 0 {
		t.Errorf("%d retired clients left after Close", n)
	}
}

// Select keeps what the client was configured with: TLS and the credentials of
// an ACL user. The new client is built from the old one's options.
func TestCONN6_SelectKeepsTLS(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedisTLS)
	pem, err := os.ReadFile(testkit.Server(t, testkit.EnvRedisTLSCA))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	tlsConf := &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12}
	raw := redis.NewClient(&redis.Options{Addr: addr, TLSConfig: tlsConf, DB: 11})
	defer raw.Close()
	raw.FlushDB(ctx)
	t.Cleanup(func() { raw.FlushDB(ctx) })
	if err := raw.Set(ctx, "k", "v", 0).Err(); err != nil {
		t.Fatal(err)
	}

	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr, TLSConfig: tlsConf}))
	defer ex.Close()
	if res := ex.Select(ctx, 11); res.Err != nil {
		t.Fatalf("Select over TLS: %v", res.Err)
	}
	if res := ex.Do(ctx, executor.Cmd{Args: []any{"DBSIZE"}}); res.Err != nil || res.Value != int64(1) {
		t.Errorf("DBSIZE = %v, %v", res.Value, res.Err)
	}
}

func TestCONN6_SelectKeepsAuth(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedis)
	seedDB(t, addr, 11, 1)
	admin := redis.NewClient(&redis.Options{Addr: addr})
	defer admin.Close()
	const user, pass = "tardis-t09", "s3cret-t09"
	if err := admin.Do(ctx, "ACL", "SETUSER", user, "on", ">"+pass, "~*", "+@all").Err(); err != nil {
		t.Skipf("server has no ACL users: %v", err) // Redis 6.0 has them; older servers would not
	}
	t.Cleanup(func() { admin.Do(ctx, "ACL", "DELUSER", user) })

	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr, Username: user, Password: pass}))
	ex.SetSecret(pass)
	defer ex.Close()
	if res := ex.Do(ctx, executor.Cmd{Args: []any{"PING"}}); res.Err != nil {
		t.Fatalf("login: %v", res.Err)
	}
	if res := ex.Select(ctx, 11); res.Err != nil {
		t.Fatalf("Select as ACL user: %v", res.Err)
	}
	if res := ex.Do(ctx, executor.Cmd{Args: []any{"DBSIZE"}}); res.Err != nil || res.Value != int64(1) {
		t.Errorf("DBSIZE = %v, %v", res.Value, res.Err)
	}
	if res := ex.Do(ctx, executor.Cmd{Args: []any{"ACL", "WHOAMI"}}); res.Value != user {
		t.Errorf("ACL WHOAMI = %v, want %s", res.Value, user)
	}
}
