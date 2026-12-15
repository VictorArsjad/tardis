package executor

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis is the real executor, backed by go-redis v9.
type Redis struct {
	recorder
	selectMu sync.Mutex // held for a whole Select
	clientMu sync.Mutex // guards client and retired, which Select replaces
	client   *redis.Client
	// base is a private copy of the options the first client was built with,
	// taken before it was used. Select builds every new client from it and never
	// from client.Options(): go-redis mutates its live options while dialling a
	// connection (initConn sets MaintNotificationsConfig.Mode = ModeDisabled
	// when the server, such as Redis 6.0, refuses the handshake), so reading
	// them while a call is in flight is a data race. Never written after
	// NewRedis. Func and interface fields (Dialer, OnConnect, credential
	// providers) and the TLSConfig pointer are shared with the clients: they are
	// the caller's and go-redis only reads them.
	base    redis.Options
	timeout time.Duration
	// retireAfter is how long a retired client lives; 0 means timeout.
	retireAfter time.Duration
	retired     []*retiredClient
}

type retiredClient struct {
	c *redis.Client
	t *time.Timer
}

// NewRedis wraps a go-redis client. Redis owns it; call Close when done.
func NewRedis(client *redis.Client) *Redis {
	base := *client.Options() // the client has not been used yet
	if base.MaintNotificationsConfig != nil {
		cfg := *base.MaintNotificationsConfig // go-redis mutates this struct in place
		base.MaintNotificationsConfig = &cfg
	}
	// NewClient stores the processor it made in the live options; a second
	// client given the same one fails to register its handlers.
	base.PushNotificationProcessor = nil
	return &Redis{client: client, base: base, timeout: DefaultTimeout}
}

// Close closes the client in use and every retired one, and stops their timers.
func (r *Redis) Close() error {
	r.clientMu.Lock()
	defer r.clientMu.Unlock()
	for _, rc := range r.retired {
		rc.t.Stop()
		rc.c.Close()
	}
	r.retired = nil
	return r.client.Close()
}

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

func (r *Redis) Tx(ctx context.Context, cmds []Cmd) []Result {
	if len(cmds) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	pipe := r.current().TxPipeline()
	cs := make([]*redis.Cmd, len(cmds))
	for i, c := range cmds {
		cs[i] = pipe.Do(ctx, c.Args...)
	}
	start := time.Now()
	_, _ = pipe.Exec(ctx) // per-command errors are read from each Cmd
	lat := time.Since(start)
	reps := make([]Reply, len(cmds))
	for i := range cmds {
		v, err := cs[i].Result()
		reps[i] = normalise(v, err)
	}
	return r.recordTx(cmds, reps, lat)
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
// Selects run one at a time (selectMu is held for the whole call), so the
// client in use after concurrent Selects is the one of the last SELECT
// recorded.
//
// The replaced client is retired, not closed: calls that started before the
// swap may still be using it. Every call is bounded by r.timeout, so a retired
// client is idle after one timeout; a timer closes it then. Close stops the
// timers and closes whatever is left.
func (r *Redis) Select(ctx context.Context, db int) Result {
	r.selectMu.Lock()
	defer r.selectMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	opts := r.base // NewClient clones the pointed-to config, so this copy stays pristine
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
	defer r.clientMu.Unlock()
	rc := &retiredClient{c: r.client}
	rc.t = time.AfterFunc(r.retireDelay(), func() {
		r.clientMu.Lock()
		defer r.clientMu.Unlock()
		if i := slices.Index(r.retired, rc); i >= 0 { // Close may have taken it
			r.retired = slices.Delete(r.retired, i, i+1)
			rc.c.Close()
		}
	})
	r.retired = append(r.retired, rc)
	r.client = next
	return res
}

// current is the client calls use now.
func (r *Redis) current() *redis.Client {
	r.clientMu.Lock()
	defer r.clientMu.Unlock()
	return r.client
}

// retireDelay is how long a replaced client is kept: one call timeout, after
// which no call that started on it can still be running.
func (r *Redis) retireDelay() time.Duration {
	if r.retireAfter > 0 {
		return r.retireAfter
	}
	return r.timeout
}
