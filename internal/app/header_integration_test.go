//go:build integration

package app_test

import (
	"regexp"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// AC-4 against a real server: every HEAD-1 field is filled from INFO and
// DBSIZE, whichever image the matrix runs (Redis 6/7, Valkey 7/8).
func TestAC4_HeaderFieldsFromRealServer(t *testing.T) {
	addr := testkit.Server(t, testkit.EnvRedis)
	ex := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	defer ex.Close()
	testkit.Guard(t, ex)

	var m tea.Model = app.New(ex, app.Options{Addr: addr, Clock: noTick})
	m, _ = run(t, m, m.Init()())
	m, _ = run(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})

	rows := headerRows(m)
	res := []string{
		`^ Server:  ` + regexp.QuoteMeta(addr) + ` db0 +Keys:    \d+$`,
		`^ Version: (Redis|Valkey) \d+\.\d+\.\d+ +Memory:  \d+(\.\d+)?[BKMGT]$`,
		`^ Role:    master +Clients: \d+$`,
	}
	for i, re := range res {
		if !regexp.MustCompile(re).MatchString(rows[i]) {
			t.Errorf("header row %d = %q\nwant it to match %s", i, rows[i], re)
		}
	}
	for _, r := range ex.Records() {
		if (r.Display() == "INFO" || r.Display() == "DBSIZE") && !r.Auto {
			t.Errorf("%s must be an auto command: %+v", r.Display(), r)
		}
	}
}
