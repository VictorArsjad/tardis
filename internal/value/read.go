// Package value reads a key's value for the value pane and turns its bytes
// into screen lines. The reader checks size first and never asks for more
// than PageSize bytes of a large value (VIEW-1, VIEW-2, ADR-0003); the formats
// are view-only (VIEW-11). It knows nothing of Bubble Tea.
package value

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// PageSize is the largest string read in one go, and the size of every window
// of a larger one (VIEW-2, VIEW-3).
const PageSize = 64 << 10

// Opened is what opening a key found out.
type Opened struct {
	Type string
	TTL  int64
	// Gone: the key does not exist (any more): TYPE said none, or it expired
	// before the read.
	Gone bool
	// Str is the value when the key is a string; other types are read by the
	// tickets that add them.
	Str *String
	Err error
}

// String is a string value as read: all of it, or one window of it.
type String struct {
	Size  int64 // STRLEN when the key was opened
	Start int64 // offset of Data in the value
	Data  []byte
}

// End is the offset just after Data.
func (s String) End() int64 { return s.Start + int64(len(s.Data)) }

// Paged reports whether Data is a window of a larger value rather than all of it.
func (s String) Paged() bool { return s.Start > 0 || s.End() < s.Size }

// More reports whether bytes follow Data.
func (s String) More() bool { return s.End() < s.Size }

// Open reads what the value pane shows: TYPE and TTL in one pipeline, then for
// a string STRLEN, then GET when it is small or the first GETRANGE window
// when it is not. The list row may be stale, so nothing is taken from it.
func Open(ctx context.Context, exec executor.Executor, key string) Opened {
	res := exec.Pipeline(ctx, []executor.Cmd{{Args: []any{"TYPE", key}}, {Args: []any{"TTL", key}}})
	if err := firstErr(res); err != nil {
		return Opened{Err: err}
	}
	typ, _ := res[0].Value.(string)
	ttl, _ := res[1].Value.(int64)
	o := Opened{Type: typ, TTL: ttl}
	switch typ {
	case "none":
		o.Gone = true
		return o
	case "string":
	default:
		return o
	}
	n := exec.Do(ctx, executor.Cmd{Args: []any{"STRLEN", key}})
	if n.Err != nil {
		o.Err = n.Err
		return o
	}
	size, _ := n.Value.(int64)
	args := []any{"GET", key}
	if size > PageSize {
		args = []any{"GETRANGE", key, 0, PageSize - 1}
	}
	r := exec.Do(ctx, executor.Cmd{Args: args})
	switch {
	case r.Err != nil:
		o.Err = r.Err
	case r.Value == nil:
		o.Gone = true // it expired or was deleted after TYPE
	default:
		o.Str = windowOf(size, bytesOf(r.Value))
		if o.Str == nil {
			o.Gone = true // STRLEN counted bytes and the read found none: it vanished or shrank
		}
	}
	return o
}

// windowOf is the first window of a string STRLEN counted size bytes of, from
// a reply of data. A GET reply is the whole string as it is now, which may be
// longer than STRLEN said (the string grew in between): it is cut to PageSize
// and its real length is the size, so the rest pages in with m. An empty reply
// for a string STRLEN called non-empty is nil.
func windowOf(size int64, data []byte) *String {
	switch {
	case len(data) == 0 && size > 0:
		return nil
	case len(data) > PageSize: // only a GET can be this long
		return &String{Size: int64(len(data)), Data: bytes.Clone(data[:PageSize])} // a copy, so the rest of the reply can be freed
	case size <= PageSize: // a whole GET: its length is the truth
		return &String{Size: int64(len(data)), Data: data}
	}
	return &String{Size: size, Data: data}
}

// ErrEnd is what Next returns when no bytes follow.
var ErrEnd = errors.New("end of value")

// Next is the window after s: GETRANGE for the next PageSize bytes. It
// replaces the window rather than adding to it, so memory stays flat.
func (s String) Next(ctx context.Context, exec executor.Executor, key string) (String, error) {
	if !s.More() {
		return s, ErrEnd
	}
	start := s.End()
	r := exec.Do(ctx, executor.Cmd{Args: []any{"GETRANGE", key, start, start + PageSize - 1}})
	if r.Err != nil {
		return s, r.Err
	}
	data := bytesOf(r.Value)
	if len(data) == 0 { // the value shrank since STRLEN
		s.Size = start
		return s, ErrEnd
	}
	return String{Size: s.Size, Start: start, Data: data}, nil
}

func bytesOf(v any) []byte {
	switch x := v.(type) {
	case string:
		return []byte(x)
	case []byte:
		return x
	case nil:
		return nil
	}
	return []byte(fmt.Sprint(v))
}

func firstErr(res []executor.Result) error {
	for _, r := range res {
		if r.Err != nil {
			return r.Err
		}
	}
	return nil
}

// RangeText is the window's byte range as the title shows it: "0-65535".
func (s String) RangeText() string {
	return strconv.FormatInt(s.Start, 10) + "-" + strconv.FormatInt(s.End()-1, 10)
}
