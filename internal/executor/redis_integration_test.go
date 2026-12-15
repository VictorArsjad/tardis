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
	"github.com/redis/go-redis/v9/maintnotifications"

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
	if !res.Record.OK() || res.Record.Display() != "PING" {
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
	target := testkit.DBPooledConns // see testkit/dbs.go
	raw := redis.NewClient(&redis.Options{Addr: addr, DB: target})
	const marker, markerValue = "tardis:conn6:pooled", "pooled"
	t.Cleanup(func() {
		raw.Unlink(ctx, marker)
		raw.Close()
	})
	if err := raw.Set(ctx, marker, markerValue, 0).Err(); err != nil {
		t.Fatal(err)
	}

	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	defer ex.Close()
	testkit.Guard(t, ex)
	// GET the marker concurrently, so several pooled connections are used.
	// The marker lives only in target, so a hit names target whatever DB 0
	// holds (other packages' tests share DB 0 in parallel).
	gets := func() []executor.Result {
		var wg sync.WaitGroup
		out := make([]executor.Result, 16)
		for i := range out {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out[i] = ex.Do(ctx, executor.Cmd{Args: []any{"GET", marker}})
			}()
		}
		wg.Wait()
		return out
	}
	for _, res := range gets() { // warm the pool on database 0
		if res.Err != nil || res.Value != nil {
			t.Fatalf("GET %s before SELECT = %v, %v; want a miss", marker, res.Value, res.Err)
		}
	}

	if res := ex.Select(ctx, target); res.Err != nil || res.Record.Display() != fmt.Sprintf("SELECT %d", target) || res.Record.Auto {
		t.Fatalf("Select = %v, record %+v", res.Err, res.Record)
	}
	for i, res := range gets() {
		if res.Err != nil || res.Value != markerValue {
			t.Errorf("call %d after SELECT: GET %s = %v, %v; want %q", i, marker, res.Value, res.Err, markerValue)
		}
	}

	// A refused SELECT leaves the database as it was.
	if res := ex.Select(ctx, 9999); res.Err == nil {
		t.Fatal("SELECT 9999 should fail")
	}
	for i, res := range gets() {
		if res.Err != nil || res.Value != markerValue {
			t.Errorf("call %d after the refused SELECT: GET %s = %v, %v; want %q", i, marker, res.Value, res.Err, markerValue)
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
	dbs := testkit.DBsConcurrentSelect
	for k, db := range dbs { // database k+1 holds k+1 keys, so DBSIZE names it
		seedDB(t, addr, db, k+1)
	}
	for round := range 100 {
		ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
		testkit.Guard(t, ex)
		var wg sync.WaitGroup
		for _, db := range dbs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if res := ex.Select(ctx, db); res.Err != nil {
					t.Error(res.Err)
				}
			}()
		}
		wg.Wait()
		var last int
		for _, r := range ex.Records() {
			fmt.Sscanf(r.Display(), "SELECT %d", &last)
		}
		want := -1
		for k, db := range dbs {
			if db == last {
				want = k + 1
			}
		}
		if want < 0 {
			t.Fatalf("round %d: last SELECT was %d, not one of the test databases %v", round, last, dbs)
		}
		res := ex.Do(ctx, executor.Cmd{Args: []any{"DBSIZE"}})
		if res.Value != int64(want) {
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
	dbs := testkit.DBsSurviveSelect
	seedDB(t, addr, dbs[0], 1)
	seedDB(t, addr, dbs[1], 2)
	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	ex.SetRetireDelay(time.Second) // calls keep the default timeout; only retirement is shortened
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
		if res := ex.Select(ctx, dbs[i%2]); res.Err != nil {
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

// go-redis writes to its live options while it dials a connection (initConn
// sets MaintNotificationsConfig.Mode when the server refuses the handshake), so
// Select must not read them. The writer below stands in for that dial; run
// with -race.
func TestCONN6_SelectDoesNotReadTheLiveOptions(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedis)
	client := redis.NewClient(&redis.Options{Addr: addr})
	ex := executor.NewRedis(client)
	testkit.Guard(t, ex)
	live := client.Options()
	if live.MaintNotificationsConfig == nil {
		t.Skip("go-redis no longer keeps a MaintNotificationsConfig in its options")
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				live.MaintNotificationsConfig.Mode = maintnotifications.ModeDisabled
				live.DB = 0
			}
		}
	}()
	for i := range 20 {
		if res := ex.Select(ctx, testkit.DBsSurviveSelect[i%2]); res.Err != nil {
			t.Errorf("Select: %v", res.Err)
		}
	}
	close(stop)
	<-done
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
	db := testkit.DBSelectTLS
	raw := redis.NewClient(&redis.Options{Addr: addr, TLSConfig: tlsConf, DB: db})
	defer raw.Close()
	raw.FlushDB(ctx)
	t.Cleanup(func() { raw.FlushDB(ctx) })
	if err := raw.Set(ctx, "k", "v", 0).Err(); err != nil {
		t.Fatal(err)
	}

	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr, TLSConfig: tlsConf}))
	defer ex.Close()
	if res := ex.Select(ctx, db); res.Err != nil {
		t.Fatalf("Select over TLS: %v", res.Err)
	}
	if res := ex.Do(ctx, executor.Cmd{Args: []any{"DBSIZE"}}); res.Err != nil || res.Value != int64(1) {
		t.Errorf("DBSIZE = %v, %v", res.Value, res.Err)
	}
}

func TestCONN6_SelectKeepsAuth(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedis)
	db := testkit.DBSelectAuth
	seedDB(t, addr, db, 1)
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
	if res := ex.Select(ctx, db); res.Err != nil {
		t.Fatalf("Select as ACL user: %v", res.Err)
	}
	if res := ex.Do(ctx, executor.Cmd{Args: []any{"DBSIZE"}}); res.Err != nil || res.Value != int64(1) {
		t.Errorf("DBSIZE = %v, %v", res.Value, res.Err)
	}
	if res := ex.Do(ctx, executor.Cmd{Args: []any{"ACL", "WHOAMI"}}); res.Value != user {
		t.Errorf("ACL WHOAMI = %v, want %s", res.Value, user)
	}
}

// Tx on a real server: the commands run between MULTI and EXEC, a command that
// fails at EXEC does not undo the others, and the log shows MULTI, the commands
// and EXEC in one pipeline. DB 0, prefix t15:, cleaned up through a raw client.
func TestTx_AgainstARealServer(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedis)
	raw := redis.NewClient(&redis.Options{Addr: addr})
	defer raw.Close()
	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	defer ex.Close()
	testkit.Guard(t, ex)
	a, str := "t15:tx:a", "t15:tx:str"
	t.Cleanup(func() { raw.Unlink(ctx, a, str) })
	if err := raw.Set(ctx, str, "not a number", 0).Err(); err != nil {
		t.Fatal(err)
	}

	res := ex.Tx(ctx, []executor.Cmd{
		{Args: []any{"SET", a, "1"}},
		{Args: []any{"INCR", str}}, // fails when EXEC runs: no rollback of the SET
		{Args: []any{"INCR", a}},
	})
	if len(res) != 3 || res[0].Err != nil || res[1].Err == nil || res[2].Err != nil || res[2].Value != int64(2) {
		t.Fatalf("results = %+v", res)
	}
	if v, _ := raw.Get(ctx, a).Result(); v != "2" {
		t.Errorf("GET %s = %q: the commands around the failed one must take effect", a, v)
	}
	var shown []string
	recs := ex.Records()
	for _, r := range recs {
		shown = append(shown, r.Display())
		if r.Pipeline == 0 || r.Pipeline != recs[0].Pipeline {
			t.Errorf("one pipeline id expected: %+v", r)
		}
	}
	want := []string{"MULTI", "SET " + a + " 1", "INCR " + str, "INCR " + a, "EXEC"}
	if strings.Join(shown, "|") != strings.Join(want, "|") {
		t.Errorf("records = %v, want %v", shown, want)
	}
	if !recs[0].Auto || !recs[len(recs)-1].Auto || recs[1].Auto {
		t.Error("MULTI and EXEC are Auto, the commands are not")
	}
}
