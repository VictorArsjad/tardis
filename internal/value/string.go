package value

import (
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

func (s stringWindow) paged() bool { return s.start > 0 || s.More() }

func (s stringWindow) Title() string {
	if s.paged() {
		if s.size == SizeUnknown {
			return fmt.Sprintf("GETRANGE %d-%d of ?", s.start, s.end()-1)
		}
		return fmt.Sprintf("GETRANGE %d-%d of %d", s.start, s.end()-1, s.size)
	}
	return sizeLabel("STRLEN", s.size)
}

func (s stringWindow) Empty() bool { return len(s.data) == 0 }

// More: with the size known, bytes remain; without it (CAP-6) a full page may
// be followed by more, and the next read says "end of value" if it was not.
func (s stringWindow) More() bool {
	if s.size == SizeUnknown {
		return len(s.data) >= PageSize
	}
	return s.end() < s.size
}

func (s stringWindow) Detect() Format {
	if s.paged() {
		return DetectWindow(s.data)
	}
	return Detect(s.data)
}

func (s stringWindow) Lines(f Format) ([]string, Note) { return Render(s.data, f, s.start) }

// openString reads STRLEN, then the first GETRANGE window. The read is
// bounded whatever STRLEN said: a string up to PageSize arrives whole in it,
// and one that grew since still yields at most PageSize bytes (VIEW-2, VIEW-3).
// There is no GET.
func openString(ctx context.Context, exec executor.Executor, key string) (Window, error) {
	size, err := sizeOf(ctx, exec, "STRLEN", key)
	if err != nil {
		return nil, err
	}
	r := exec.Do(ctx, executor.Cmd{Args: []any{"GETRANGE", key, 0, PageSize - 1}})
	if r.Err != nil {
		return nil, r.Err
	}
	data := bytesOf(r.Value)
	if len(data) == 0 && size > 0 {
		return nil, ErrGone // it expired or was deleted after STRLEN, or shrank to nothing
	}
	if len(data) == 0 && size == SizeUnknown { // CAP-6: no STRLEN to compare with, so ask whether the key is still there
		switch gone, err := isGone(ctx, exec, key); {
		case err != nil && !executor.Denied(err):
			return nil, err
		case err == nil && gone:
			return nil, ErrGone
		}
	}
	return stringWindow{size: size, data: data}, nil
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
		return s, endOrGone(ctx, exec, key)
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

// StringText is the whole string a window holds, for editing: ok is false when
// w is not a string window. whole is false when the window holds only a page
// of a larger string; size is then the string's length, for the message.
func StringText(w Window) (data []byte, whole bool, size int64, ok bool) {
	s, isStr := w.(stringWindow)
	if !isStr {
		return nil, false, 0, false
	}
	size = s.size
	if size == SizeUnknown {
		size = s.end() // the bytes read so far: all that is known
	}
	return s.data, !s.paged(), size, true
}
