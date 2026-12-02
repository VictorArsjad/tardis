package executor

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis is the real executor, backed by go-redis v9.
type Redis struct {
	recorder
	clientMu sync.Mutex // guards client, which Select replaces
	client   *redis.Client
	timeout  time.Duration
}

// NewRedis wraps a go-redis client. Redis owns it; call Close when done.
func NewRedis(client *redis.Client) *Redis {
	return &Redis{client: client, timeout: DefaultTimeout}
}

func (r *Redis) Close() error { return r.current().Close() }

func (r *Redis) Do(ctx context.Context, c Cmd) Result {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	start := time.Now()
	v, err := r.current().Do(ctx, c.Args...).Result()
	return r.record(c, normalise(v, err), time.Since(start))
}

func (r *Redis) Pipeline(ctx context.Context, cmds []Cmd) []Result {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	id := r.nextPipeline() // before Exec, so ids follow send order
	pipe := r.current().Pipeline()
	cs := make([]*redis.Cmd, len(cmds))
	for i, c := range cmds {
		cs[i] = pipe.Do(ctx, c.Args...)
	}
	start := time.Now()
	_, _ = pipe.Exec(ctx) // per-command errors are read from each Cmd
	lat := time.Since(start)
	out := make([]Result, len(cmds))
	for i, c := range cmds {
		v, err := cs[i].Result()
		out[i] = r.recordIn(id, c, normalise(v, err), lat)
	}
	return out
}

// normalise treats a nil reply (redis.Nil) as success with no value.
func normalise(v any, err error) Reply {
	if errors.Is(err, redis.Nil) {
		return Reply{}
	}
	return Reply{Value: v, Err: err}
}

// Select switches database by building a new client for it, proving it with
// SELECT n, and swapping it in. go-redis pools connections and a bare SELECT
// reaches only the one it ran on, so the database has to be part of the
// client's options (every pooled connection selects it when it is dialled). If
// Redis refuses (index out of range), the old client stays.
//
// The old client is closed once calls that started before the swap must have
// ended (the executor's timeout), so none of them fails mid-flight.
func (r *Redis) Select(ctx context.Context, db int) Result {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	opts := *r.current().Options()
	opts.DB = db
	next := redis.NewClient(&opts)
	cmd := Cmd{Args: []any{"SELECT", db}}
	start := time.Now()
	v, err := next.Do(ctx, cmd.Args...).Result()
	res := r.record(cmd, normalise(v, err), time.Since(start))
	if err != nil {
		next.Close()
		return res
	}
	r.clientMu.Lock()
	old := r.client
	r.client = next
	r.clientMu.Unlock()
	time.AfterFunc(r.timeout, func() { old.Close() })
	return res
}

// current is the client calls use now.
func (r *Redis) current() *redis.Client {
	r.clientMu.Lock()
	defer r.clientMu.Unlock()
	return r.client
}
