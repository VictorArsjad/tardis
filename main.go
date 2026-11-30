// Command tardis is a terminal UI for Redis.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/redis/go-redis/v9"

	"github.com/VictorArsjad/tardis/internal/app"
	"github.com/VictorArsjad/tardis/internal/config"
	"github.com/VictorArsjad/tardis/internal/connection"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/version"
)

func main() {
	redis.SetLogger(quiet{}) // go-redis logs to stderr, which would corrupt the UI
	os.Exit(run(os.Args[1:], environ(), os.Stdout, os.Stderr, startUI))
}

// run is main without os.Exit: it resolves the config, connects, and only then
// calls startUI. A bad argument exits 2; a failed connection exits 1 with one
// line on stderr and never starts the UI (CONN-9).
func run(args []string, env map[string]string, stdout, stderr io.Writer,
	startUI func(executor.Executor, app.Options) error) int {
	cfg, warns, err := config.Resolve(args, env)
	if err != nil {
		fmt.Fprintln(stderr, "tardis:", err)
		return 2
	}
	for _, w := range warns {
		fmt.Fprintln(stderr, w)
	}
	switch {
	case cfg.Help:
		fmt.Fprint(stdout, config.Usage)
		return 0
	case cfg.Version:
		fmt.Fprint(stdout, version.Text(version.Version, env))
		return 0
	}

	ex, err := connection.Dial(context.Background(), cfg)
	if err != nil {
		fmt.Fprintln(stderr, "tardis:", err)
		return 1
	}
	defer ex.Close()
	if err := startUI(ex, app.Options{Addr: cfg.Addr(), DB: cfg.DB}); err != nil {
		fmt.Fprintln(stderr, "tardis:", err)
		return 1
	}
	return 0
}

func startUI(ex executor.Executor, opts app.Options) error {
	_, err := tea.NewProgram(app.New(ex, opts)).Run()
	return err
}

func environ() map[string]string {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	return env
}

// quiet drops go-redis's own log lines.
type quiet struct{}

func (quiet) Printf(context.Context, string, ...interface{}) {}
