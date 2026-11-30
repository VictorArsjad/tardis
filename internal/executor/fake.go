package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Fake replays scripted replies by command name and records like the real
// executor does.
type Fake struct {
	recorder
	mu      sync.Mutex
	scripts map[string]scripted
}

type scripted struct {
	reply   Reply
	latency time.Duration
}

// TB is the part of testing.TB a Fake needs to guard itself.
type TB interface {
	Helper()
	Cleanup(func())
	Errorf(format string, args ...any)
}

// NewFake returns a Fake that fails t at cleanup if it was ever sent a command
// NFR-10 forbids (KEYS, DEL, ...). The check is registered here so no test can
// forget it.
func NewFake(t TB) *Fake {
	t.Helper()
	f := &Fake{scripts: map[string]scripted{}}
	t.Cleanup(func() {
		for _, v := range ForbiddenIn(f.Records()) {
			t.Errorf("forbidden command sent (NFR-10): %s", v)
		}
	})
	return f
}

// Script sets the reply for a command name (case-insensitive) and the
// latency recorded for it.
func (f *Fake) Script(name string, r Reply, latency time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scripts[strings.ToUpper(name)] = scripted{r, latency}
}

func (f *Fake) Do(_ context.Context, c Cmd) Result {
	f.mu.Lock()
	s, ok := f.scripts[strings.ToUpper(fmt.Sprint(c.Args[0]))]
	f.mu.Unlock()
	if !ok {
		return f.record(c, Reply{Err: errors.New("fake: no scripted reply")}, 0)
	}
	return f.record(c, s.reply, s.latency)
}

func (f *Fake) Pipeline(ctx context.Context, cmds []Cmd) []Result {
	out := make([]Result, len(cmds))
	for i, c := range cmds {
		out[i] = f.Do(ctx, c)
	}
	return out
}
