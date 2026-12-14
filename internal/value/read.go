// Package value reads a key's value for the value pane and turns it into
// screen lines. The readers check size first and never ask for more than one
// page of a large value (VIEW-1, VIEW-2, ADR-0003); the formats are view-only
// (VIEW-11). It knows nothing of Bubble Tea.
//
// The pane talks to a Window, whatever the key's type. A window is one of two
// kinds: TextWindow (a string: lines to wrap) or Table (a hash, a set, a list, a
// sorted set, a stream: rows with columns and a selected row). A new type adds one
// reader to Open's switch and implements one of the two kinds.
package value

import (
	"context"
	"errors"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// PageSize is the largest string read in one go, and the size of every window
// of a larger one (VIEW-2, VIEW-3).
const PageSize = 64 << 10

// Info is what TYPE and TTL say of a key, as of the moment they were sent.
type Info struct {
	Type string // "none" when the key does not exist
	TTL  int64  // seconds; -1 for none
}

// Gone reports that the key does not exist (any more).
func (i Info) Gone() bool { return i.Type == "none" }

// Probe sends TYPE and TTL in one pipeline. The list row may be stale, so the
// value pane asks again before it reads anything.
func Probe(ctx context.Context, exec executor.Executor, key string) (Info, error) {
	res := exec.Pipeline(ctx, []executor.Cmd{{Args: []any{"TYPE", key}}, {Args: []any{"TTL", key}}})
	for _, r := range res {
		if r.Err != nil {
			return Info{}, r.Err
		}
	}
	typ, _ := res[0].Value.(string)
	ttl, _ := res[1].Value.(int64)
	return Info{Type: typ, TTL: ttl}, nil
}

// Window is what the value pane shows of a key: all of its value, or one page.
// It holds only what TextWindow and Table share; every window is one of the two.
// A Window is immutable; Next returns the following one.
type Window interface {
	// Title is the size part of the pane title: "STRLEN 42", or for a page
	// "GETRANGE 0-65535 of 104857600".
	Title() string
	// Empty reports that there is nothing to show.
	Empty() bool
	// Detect is the format the window opens in (VIEW-10).
	Detect() Format
	// More reports whether a page follows.
	More() bool
	// Next reads the following page, which replaces this one: memory stays
	// flat however long the value is. At the end it returns ErrEnd (with the
	// window as it now knows it); if the key was deleted or expired since,
	// ErrGone.
	Next(ctx context.Context, exec executor.Executor, key string) (Window, error)
}

// TextWindow is a Window of bytes shown as lines the pane wraps: a string.
type TextWindow interface {
	Window
	// Lines is the window in format f, not yet wrapped; note is set when f
	// could not be honoured (see Render).
	Lines(f Format) (lines []string, note Note)
}

// Ordered is a Table whose rows can be read oldest or newest first: a stream.
type Ordered interface {
	Table
	// Order is the order the window is read in.
	Order() Order
	// Reorder reads the first window of the key in the other order. It returns
	// ErrGone if the key no longer exists.
	Reorder(ctx context.Context, exec executor.Executor, key string) (Window, error)
}

// Opened is a key as the value pane opens it.
type Opened struct {
	Info Info
	// Window is nil when the key is gone, and for a type tardis cannot open
	// (keys.Supported says which).
	Window Window
}

// Open probes the key and reads its first window. A key that does not exist,
// or vanishes between the probe and the read, comes back with Info.Gone().
func Open(ctx context.Context, exec executor.Executor, key string) (Opened, error) {
	info, err := Probe(ctx, exec, key)
	if err != nil || info.Gone() {
		return Opened{Info: info}, err
	}
	var w Window
	switch info.Type {
	case "string":
		w, err = openString(ctx, exec, key)
	case "hash":
		w, err = openHash(ctx, exec, key)
	case "set":
		w, err = openSet(ctx, exec, key)
	case "list":
		w, err = openList(ctx, exec, key)
	case "zset":
		w, err = openZSet(ctx, exec, key)
	case "stream":
		w, err = openStream(ctx, exec, key, Oldest)
	default:
		return Opened{Info: info}, nil
	}
	if errors.Is(err, ErrGone) {
		return Opened{Info: Info{Type: "none"}}, nil
	}
	return Opened{Info: info, Window: w}, err
}

// ErrGone is what a reader returns when the key no longer exists: after the
// probe, or when Next, or a stream's Reorder, finds it deleted or expired
// (VIEW-12). Open turns it into Info.Gone().
var ErrGone = errors.New("key no longer exists")

// ErrEnd is what Next returns when no bytes follow.
var ErrEnd = errors.New("end of value")
