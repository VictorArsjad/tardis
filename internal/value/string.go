package value

import (
	"bytes"
	"context"
	"fmt"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// stringWindow is a string value as read: all of it, or one range of it.
type stringWindow struct {
	size  int64 // the string's length
	start int64 // offset of data in the string
	data  []byte
}

func (s stringWindow) end() int64 { return s.start + int64(len(s.data)) }

func (s stringWindow) paged() bool { return s.start > 0 || s.end() < s.size }

func (s stringWindow) Title() string {
	if s.paged() {
		return fmt.Sprintf("GETRANGE %d-%d of %d", s.start, s.end()-1, s.size)
	}
	return fmt.Sprintf("STRLEN %d", s.size)
}

func (s stringWindow) Empty() bool { return len(s.data) == 0 }

func (s stringWindow) More() bool { return s.end() < s.size }

func (s stringWindow) Detect() Format {
	if s.paged() {
		return DetectWindow(s.data)
	}
	return Detect(s.data)
}

func (s stringWindow) Lines(f Format) ([]string, string) { return Render(s.data, f, s.start) }

// openString reads STRLEN, then GET when the string is small or the first
// GETRANGE window when it is not.
func openString(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	n := exec.Do(ctx, executor.Cmd{Args: []any{"STRLEN", key}})
	if n.Err != nil {
		return nil, n.Err
	}
	size, _ := n.Value.(int64)
	args := []any{"GET", key}
	if size > PageSize {
		args = []any{"GETRANGE", key, 0, PageSize - 1}
	}
	r := exec.Do(ctx, executor.Cmd{Args: args})
	switch {
	case r.Err != nil:
		return nil, r.Err
	case r.Value == nil:
		return nil, errVanished // it expired or was deleted after TYPE
	}
	w := firstWindow(size, bytesOf(r.Value))
	if w == nil {
		return nil, errVanished // STRLEN counted bytes and the read found none
	}
	return w, nil
}

// firstWindow is the first window of a string STRLEN counted size bytes of,
// from a reply of data. A GET reply is the whole string as it is now, which
// may be longer than STRLEN said (the string grew in between): it is cut to
// PageSize and its real length is the size, so the rest pages in with m. An
// empty reply for a string STRLEN called non-empty is nil.
func firstWindow(size int64, data []byte) Window {
	switch {
	case len(data) == 0 && size > 0:
		return nil
	case len(data) > PageSize: // only a GET can be this long
		return stringWindow{size: int64(len(data)), data: bytes.Clone(data[:PageSize])} // a copy, so the rest of the reply can be freed
	case size <= PageSize: // a whole GET: its length is the truth
		return stringWindow{size: int64(len(data)), data: data}
	}
	return stringWindow{size: size, data: data}
}

// Next is the window after s: GETRANGE for the next PageSize bytes. If the
// string shrank since STRLEN and nothing is there, the size is cut back to
// where the window ends and ErrEnd comes with that window.
func (s stringWindow) Next(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	if !s.More() {
		return s, ErrEnd
	}
	start := s.end()
	r := exec.Do(ctx, executor.Cmd{Args: []any{"GETRANGE", key, start, start + PageSize - 1}})
	if r.Err != nil {
		return s, r.Err
	}
	data := bytesOf(r.Value)
	if len(data) == 0 { // the string shrank: this is the end
		s.size = start
		return s, ErrEnd
	}
	return stringWindow{size: s.size, start: start, data: data}, nil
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
