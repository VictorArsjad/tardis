// Command tardis is a terminal UI for Redis.
package main

import (
	"context"
	"errors"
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
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/theme"
	"github.com/VictorArsjad/tardis/internal/version"
)

func main() {
	redis.SetLogger(quiet{}) // go-redis logs to stderr, which would corrupt the UI
	os.Exit(run(os.Args[1:], environ(), os.Stdout, os.Stderr, startUI, showClusterScreen))
}

// run is main without os.Exit: it resolves the config, connects, and only then
// calls startUI. A bad argument exits 2; a failed connection exits 1 with one
// line on stderr and never starts the UI (CONN-9).
func run(args []string, env map[string]string, stdout, stderr io.Writer,
	startUI func(executor.Executor, app.Options) error, showCluster func() error) int {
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
	if errors.Is(err, connection.ErrCluster) {
		if err := showCluster(); err != nil {
			fmt.Fprintln(stderr, "tardis:", err)
		}
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, "tardis:", err)
		return 1
	}
	defer ex.Close()
	if err := startUI(ex, uiOptions(cfg.Addr(), cfg.DB, cfg.ReadOnly, cfg.Minimal, env)); err != nil {
		fmt.Fprintln(stderr, "tardis:", err)
		return 1
	}
	return 0
}

// uiOptions are the session facts the UI gets. The theme (colour, ASCII) is
// decided here, once, from the environment (theme.Detect).
func uiOptions(addr string, db int, readOnly, minimal bool, env map[string]string) app.Options {
	return app.Options{Addr: addr, DB: db, Theme: theme.Detect(env), ReadOnly: readOnly, Minimal: minimal}
}

func startUI(ex executor.Executor, opts app.Options) error {
	final, err := tea.NewProgram(app.New(ex, opts)).Run()
	return finish(final, err)
}

// finish is the error the program ends with: the program's own, or the reason
// the UI could not go on (SCAN refused, CAP-5), so the exit code is 1 and the
// reason stays in the terminal after the error screen is gone.
func finish(final tea.Model, err error) error {
	if err != nil {
		return err
	}
	if m, ok := final.(app.Model); ok {
		return m.Failure()
	}
	return nil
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

// clusterScreen replaces the UI on a cluster node (CONN-8); any key leaves it.
type clusterScreen struct{}

func (clusterScreen) Init() tea.Cmd { return nil }

func (m clusterScreen) Update(ev tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := ev.(tea.KeyPressMsg); ok {
		return m, tea.Quit
	}
	return m, nil
}

func (clusterScreen) View() tea.View {
	v := tea.NewView(msg.ClusterNode + "\n\n" + msg.PressAnyKey + "\n")
	v.AltScreen = true
	return v
}

func showClusterScreen() error {
	_, err := tea.NewProgram(clusterScreen{}).Run()
	return err
}

// quiet drops go-redis's own log lines.
type quiet struct{}

func (quiet) Printf(context.Context, string, ...interface{}) {}
