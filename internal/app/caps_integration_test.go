//go:build integration

package app_test

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/config"
	"github.com/VictorArsjad/tardis/internal/connection"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// AC-16: against a real server, a user created with ACL SETUSER that may not
// run INFO, DBSIZE or UNLINK (a managed service's disabled commands, as far as
// ACLs can model them). tardis connects AS that user, as the program does
// (connection.Dial, AUTH with the user's name and password): it does not crash,
// each disabled feature is flashed once, the header shows "-", and `d` is gone.
func TestAC16_RestrictedUserAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	addr := testkit.Server(t, testkit.EnvRedis)
	admin := rawClient(t, 0)
	const user, pw = "t21-restricted", "t21-pw"
	if err := admin.Do(ctx, "ACL", "SETUSER", user, "on", ">"+pw, "~*", "+@all", "-info", "-dbsize", "-unlink").Err(); err != nil {
		t.Fatalf("ACL SETUSER (Redis 6.0+ and Valkey have it): %v", err)
	}
	t.Cleanup(func() { admin.Do(ctx, "ACL", "DELUSER", user) })
	key := "t21:ac16:k"
	if err := admin.Set(ctx, key, "v", 0).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Unlink(ctx, key) })

	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(port)
	ex, err := connection.Dial(ctx, config.Config{Host: host, Port: p, User: user, Password: pw})
	if err != nil {
		t.Fatalf("a restricted user must still connect: %v", err)
	}
	t.Cleanup(func() { ex.Close() })
	testkit.Guard(t, ex)

	c := &clock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	var m tea.Model = app.New(ex, app.Options{Addr: addr, Clock: c})
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 200, Height: 30})
	for range 2 { // later refreshes ask for neither INFO nor DBSIZE
		m = c.fireWait(t, m, 5*time.Second)
	}
	rows := headerRows(m)
	for i, want := range []string{"Keys:    -", "Memory:  -", "Clients: -"} {
		if !strings.Contains(rows[i], want) {
			t.Errorf("header row %d = %q, want %q", i, rows[i], want)
		}
	}
	if !strings.Contains(rows[1], "Version: -") || strings.Contains(strings.Join(rows, ""), "stale") {
		t.Errorf("header = %v", rows)
	}

	m = filterTo(t, m, key)
	m = press(t, m, "d", "y") // UNLINK: NOPERM
	all, m := flashesOver(t, m, c)
	for _, want := range []string{"INFO not allowed", "DBSIZE not allowed", "UNLINK not allowed"} {
		if n := strings.Count(all, want); n != 1 {
			t.Errorf("%q flashed %d times in\n%s", want, n, all)
		}
	}
	if hint, _ := bars(m); strings.Contains(hint, "delete") {
		t.Errorf("hint bar = %q, want d hidden", hint)
	}
	if n, _ := admin.Exists(ctx, key).Result(); n != 1 {
		t.Errorf("the key was removed by a user who may not UNLINK")
	}
	var info, dbsize int
	for _, r := range ex.Records() {
		switch r.Display() {
		case "INFO":
			info++
		case "DBSIZE":
			dbsize++
		}
	}
	if info != 1 || dbsize != 1 {
		t.Errorf("INFO sent %d times, DBSIZE %d; each refused command is sent once", info, dbsize)
	}
	if strings.Contains(screen(m), "Press any key") {
		t.Errorf("the SCAN-refused screen is showing:\n%s", screen(m))
	}
}
