package raw

import (
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
)

// Limits on what one reply draws (RAW-3). The transfer itself is not bounded
// here: only the guard's size check (ticket 19) keeps a huge reply off the wire.
const (
	MaxItems     = 1000 // scalars and empty containers drawn, counted across nesting
	MaxBulkBytes = 4096 // bytes of one bulk string drawn
)

// Rendered is a reply as redis-cli would print it, one entry per line.
type Rendered struct {
	Lines     []string
	Truncated bool // the reply had more than MaxItems; the caller adds the note
}

// Render draws a reply. v is what go-redis returns for a command: nil, string,
// int64, float64, bool, *big.Int, error, []any and map[any]any (RESP3), with
// those nested.
func Render(v any) Rendered {
	r := &renderer{left: MaxItems}
	lines := r.value(v)
	return Rendered{Lines: lines, Truncated: r.truncated}
}

// RenderText draws a bulk string as the lines it holds, for the replies that
// are text for people (INFO): redis-cli prints those unquoted. Lines are made
// safe to draw, cut at MaxBulkBytes each, and at most MaxItems of them.
func RenderText(s string) Rendered {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	r := Rendered{}
	for _, l := range lines {
		if len(r.Lines) == MaxItems {
			r.Truncated = true
			break
		}
		l = strings.TrimSuffix(l, "\r")
		cut := len(l) > MaxBulkBytes
		l = layout.EscapeName(layout.CutBytes(l, MaxBulkBytes))
		if cut {
			l += msg.RawCut
		}
		r.Lines = append(r.Lines, l)
	}
	return r
}

// RenderError draws an error reply, given as the text of the error.
func RenderError(text string) Rendered {
	return Rendered{Lines: []string{msg.RawError + layout.EscapeName(text)}}
}

type renderer struct {
	left      int
	truncated bool
}

// take uses one item of the budget; false when it is spent.
func (r *renderer) take() bool {
	if r.left == 0 {
		r.truncated = true
		return false
	}
	r.left--
	return true
}

func (r *renderer) value(v any) []string {
	switch x := v.(type) {
	case []any:
		return r.array(x)
	case map[any]any:
		return r.hash(x)
	}
	if !r.take() {
		return nil
	}
	switch x := v.(type) {
	case nil:
		return []string{msg.RawNil}
	case int64:
		return []string{msg.RawInteger + strconv.FormatInt(x, 10)}
	case *big.Int:
		return []string{msg.RawBigNumber + x.String()}
	case float64:
		return []string{msg.RawDouble + strconv.FormatFloat(x, 'g', -1, 64)}
	case bool:
		if x {
			return []string{msg.RawTrue}
		}
		return []string{msg.RawFalse}
	case error:
		return []string{msg.RawError + layout.EscapeName(x.Error())}
	case string:
		return []string{bulk(x)}
	}
	return []string{bulk(fmt.Sprint(v))}
}

// bulk is a bulk string with at most MaxBulkBytes of it drawn.
func bulk(s string) string {
	if len(s) > MaxBulkBytes {
		return layout.Quote(layout.CutBytes(s, MaxBulkBytes)) + msg.RawCut
	}
	return layout.Quote(s)
}

func (r *renderer) array(a []any) []string {
	if len(a) == 0 {
		if !r.take() {
			return nil
		}
		return []string{msg.RawEmptyList}
	}
	w := len(strconv.Itoa(len(a)))
	var out []string
	for i, e := range a {
		if r.left == 0 {
			r.truncated = true
			break
		}
		out = nest(out, fmt.Sprintf("%*d) ", w, i+1), r.value(e))
	}
	return out
}

func (r *renderer) hash(m map[any]any) []string {
	if len(m) == 0 {
		if !r.take() {
			return nil
		}
		return []string{msg.RawEmptyMap}
	}
	type entry struct {
		key string
		val any
	}
	es := make([]entry, 0, len(m))
	for k, v := range m {
		key := r.keyText(k)
		es = append(es, entry{key, v})
	}
	sort.Slice(es, func(i, j int) bool { return es[i].key < es[j].key })
	w := len(strconv.Itoa(len(es)))
	var out []string
	for i, e := range es {
		if r.left < 2 { // an entry is its key and at least one item of its value
			r.truncated = true
			break
		}
		r.left--
		out = nest(out, fmt.Sprintf("%*d# %s => ", w, i+1, e.key), r.value(e.val))
	}
	return out
}

// keyText is a map key on one line.
func (r *renderer) keyText(k any) string {
	if s, ok := k.(string); ok {
		return bulk(s)
	}
	sub := (&renderer{left: MaxItems}).value(k)
	if len(sub) == 0 {
		return ""
	}
	return sub[0]
}

// nest adds sub's lines to out as the content of prefix: the first line follows
// the prefix, the others are indented under it, as redis-cli draws nesting.
func nest(out []string, prefix string, sub []string) []string {
	pad := strings.Repeat(" ", utf8.RuneCountInString(prefix))
	for i, l := range sub {
		if i == 0 {
			out = append(out, prefix+l)
		} else {
			out = append(out, pad+l)
		}
	}
	return out
}
