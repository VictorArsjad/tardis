// Command tardis is a terminal UI for Redis.
package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/executor"
)

// Connection flags arrive in ticket 03; until then tardis targets the local default.
const addr = "127.0.0.1:6379"

func main() {
	exec := executor.NewRedis(redis.NewClient(&redis.Options{Addr: addr}))
	defer exec.Close()
	if _, err := tea.NewProgram(app.New(exec, app.Options{Addr: addr})).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "tardis:", err)
		os.Exit(1)
	}
}
