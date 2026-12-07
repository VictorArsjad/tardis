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
	fn      func(args []any) Reply // when set, computes the reply from the command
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
	f.scripts[strings.ToUpper(name)] = scripted{reply: r, latency: latency}
}

// ScriptFunc sets a reply computed from the command's arguments (for SCAN
// pages, per-key TYPE and TTL, ...). Latency recorded is 0.
func (f *Fake) ScriptFunc(name string, fn func(args []any) Reply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scripts[strings.ToUpper(name)] = scripted{fn: fn}
}

func (f *Fake) reply(c Cmd) (Reply, time.Duration) {
	f.mu.Lock()
	s, ok := f.scripts[strings.ToUpper(fmt.Sprint(c.Args[0]))]
	f.mu.Unlock()
	switch {
	case !ok:
		return Reply{Err: errors.New("fake: no scripted reply")}, 0
	case s.fn != nil:
		return s.fn(c.Args), s.latency
	}
	return s.reply, s.latency
}

func (f *Fake) Do(_ context.Context, c Cmd) Result {
	rep, lat := f.reply(c)
	return f.record(c, rep, lat)
}

// Pipeline records one record per command, all sharing a pipeline id.
func (f *Fake) Pipeline(_ context.Context, cmds []Cmd) []Result {
	id := f.nextPipeline()
	out := make([]Result, len(cmds))
	for i, c := range cmds {
		rep, lat := f.reply(c)
		out[i] = f.recordIn(id, c, rep, lat)
	}
	return out
}

// Tx replays the scripted reply of each command, like Pipeline, and records
// MULTI, the commands and EXEC (see Executor.Tx). Every command is run: a
// failure in the middle does not stop the rest, as on a real server.
func (f *Fake) Tx(_ context.Context, cmds []Cmd) []Result {
	if len(cmds) == 0 {
		return nil
	}
	reps := make([]Reply, len(cmds))
	var lat time.Duration
	for i, c := range cmds {
		var l time.Duration
		reps[i], l = f.reply(c)
		lat = max(lat, l)
	}
	return f.recordTx(cmds, reps, lat)
}

// Select records SELECT n and replays the scripted reply for SELECT.
func (f *Fake) Select(ctx context.Context, db int) Result {
	return f.Do(ctx, Cmd{Args: []any{"SELECT", db}})
}

// SetNow makes the Fake stamp its records with fn instead of the wall clock,
// so a screen showing the time (the command log) can be a golden.
func (f *Fake) SetNow(fn func() time.Time) {
	f.recorder.mu.Lock()
	f.recorder.now = fn
	f.recorder.mu.Unlock()
}
