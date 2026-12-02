package executor

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis is the real executor, backed by go-redis v9.
type Redis struct {
	recorder
	client  *redis.Client
	timeout time.Duration
}

// NewRedis wraps a go-redis client. Redis owns it; call Close when done.
func NewRedis(client *redis.Client) *Redis {
	return &Redis{client: client, timeout: DefaultTimeout}
}

func (r *Redis) Close() error { return r.client.Close() }

func (r *Redis) Do(ctx context.Context, c Cmd) Result {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	start := time.Now()
	v, err := r.client.Do(ctx, c.Args...).Result()
	return r.record(c, normalise(v, err), time.Since(start))
}

func (r *Redis) Pipeline(ctx context.Context, cmds []Cmd) []Result {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	id := r.nextPipeline() // before Exec, so ids follow send order
	pipe := r.client.Pipeline()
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
