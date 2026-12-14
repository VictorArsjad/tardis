package raw_test

import (
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/VictorArsjad/tardis/internal/raw"
)

type redisErr string

func (e redisErr) Error() string { return string(e) }

func TestRAW3_RenderEveryShape(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    any
		err  error
		want []string
	}{
		{"integer", int64(5), nil, []string{"(integer) 5"}},
		{"negative", int64(-1), nil, []string{"(integer) -1"}},
		{"bulk", "hello", nil, []string{`"hello"`}},
		{"empty bulk", "", nil, []string{`""`}},
		{"quote and backslash", `a"b\c`, nil, []string{`"a\"b\\c"`}},
		{"newline tab", "a\nb\tc\r", nil, []string{`"a\nb\tc\r"`}},
		{"binary", "a\x00\xffz", nil, []string{`"a\x00\xffz"`}},
		{"utf8 kept", "héllo", nil, []string{`"héllo"`}},
		{"escape byte", "\x1b[31m", nil, []string{`"\x1b[31m"`}},
		{"nil", nil, nil, []string{"(nil)"}},
		{"double", 1.5, nil, []string{"(double) 1.5"}},
		{"true", true, nil, []string{"(true)"}},
		{"false", false, nil, []string{"(false)"}},
		{"error", nil, errors.New("ERR unknown command 'FOO'"), []string{"(error) ERR unknown command 'FOO'"}},
		{"error with control", nil, errors.New("ERR bad\x1b[2J"), []string{`(error) ERR bad\x1b[2J`}},
		{"empty array", []any{}, nil, []string{"(empty array)"}},
		{"array", []any{"a", int64(2), nil}, nil, []string{`1) "a"`, `2) (integer) 2`, `3) (nil)`}},
		{"nested", []any{[]any{"a", "b"}, "c", []any{}}, nil,
			[]string{`1) 1) "a"`, `   2) "b"`, `2) "c"`, `3) (empty array)`}},
		{"deeply nested", []any{[]any{[]any{int64(1)}}}, nil, []string{`1) 1) 1) (integer) 1`}},
		{"error element", []any{"a", redisErr("WRONGTYPE x")}, nil, []string{`1) "a"`, `2) (error) WRONGTYPE x`}},
		{"empty map", map[any]any{}, nil, []string{"(empty hash)"}},
		{"map", map[any]any{"name": "Ana", "age": int64(3)}, nil, []string{`1# "age" => (integer) 3`, `2# "name" => "Ana"`}},
		{"map with array", map[any]any{"k": []any{"x", "y"}}, nil, []string{`1# "k" => 1) "x"`, `          2) "y"`}},
		{"array of maps", []any{map[any]any{"k": "v"}}, nil, []string{`1) 1# "k" => "v"`}},
		{"ten items align", tenItems(), nil, nil}, // checked below
	} {
		got := render(tc.v, tc.err)
		if tc.name == "ten items align" {
			if got.Lines[0] != ` 1) "0"` || got.Lines[9] != `10) "9"` {
				t.Errorf("%s: %q", tc.name, got.Lines)
			}
			continue
		}
		if !reflect.DeepEqual(got.Lines, tc.want) {
			t.Errorf("%s: got\n%q\nwant\n%q", tc.name, got.Lines, tc.want)
		}
		if got.Truncated {
			t.Errorf("%s: truncated", tc.name)
		}
	}
}

// render is Render for a value, or RenderError for an error.
func render(v any, err error) raw.Rendered {
	if err != nil {
		return raw.RenderError(err.Error())
	}
	return raw.Render(v)
}

func TestRAW3_BigNumberAndTheRuneBoundaryOfTheBulkCut(t *testing.T) {
	n, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	if got := raw.Render(n).Lines; !reflect.DeepEqual(got, []string{"(big number) 123456789012345678901234567890"}) {
		t.Errorf("big number: %q", got)
	}
	// 4,096 is not a multiple of 3: a byte cut would split a euro sign.
	got := raw.Render(strings.Repeat("€", 3000)).Lines[0]
	if strings.Contains(got, `\x`) || !strings.HasSuffix(got, `…`) {
		t.Errorf("the cut split a character: …%s", got[len(got)-20:])
	}
}

func tenItems() []any {
	var v []any
	for i := 0; i < 10; i++ {
		v = append(v, fmt.Sprint(i))
	}
	return v
}

func TestRAW3_TruncatesAtAThousandItemsCountedAcrossNesting(t *testing.T) {
	flat := make([]any, 1500)
	for i := range flat {
		flat[i] = int64(i)
	}
	got := raw.Render(flat)
	if !got.Truncated || len(got.Lines) != 1000 {
		t.Fatalf("flat: truncated=%v lines=%d", got.Truncated, len(got.Lines))
	}
	if got.Lines[999] != "1000) (integer) 999" {
		t.Errorf("last line %q", got.Lines[999])
	}

	// 600 arrays of 2: 1,200 leaves, so the cut falls inside the 500th array.
	nested := make([]any, 600)
	for i := range nested {
		nested[i] = []any{int64(i), int64(i)}
	}
	got = raw.Render(nested)
	if !got.Truncated {
		t.Fatalf("nested: truncated=%v", got.Truncated)
	}
	if n := strings.Count(strings.Join(got.Lines, "\n"), "(integer)"); n != 1000 {
		t.Errorf("nested: %d integers rendered", n)
	}

	exact := make([]any, 1000)
	for i := range exact {
		exact[i] = "x"
	}
	if got = raw.Render(exact); got.Truncated || len(got.Lines) != 1000 {
		t.Errorf("exactly 1,000 items is not truncated: %v %d", got.Truncated, len(got.Lines))
	}

	m := map[any]any{}
	for i := 0; i < 1200; i++ {
		m[fmt.Sprintf("k%04d", i)] = "v"
	}
	if got = raw.Render(m); !got.Truncated || strings.Count(strings.Join(got.Lines, "\n"), "=>") != 500 {
		t.Errorf("map: truncated=%v lines=%d", got.Truncated, len(got.Lines))
	}
}

func TestRAW3_OneBulkStringIsBoundedInTheRender(t *testing.T) {
	got := raw.Render(strings.Repeat("a", 1<<20))
	if len(got.Lines) != 1 || len(got.Lines[0]) > raw.MaxBulkBytes+16 || !strings.HasSuffix(got.Lines[0], "…") {
		t.Errorf("%d lines, first %d bytes", len(got.Lines), len(got.Lines[0]))
	}
	exact := raw.Render(strings.Repeat("a", raw.MaxBulkBytes))
	if strings.Contains(exact.Lines[0], "…") {
		t.Errorf("a bulk of exactly the limit is not cut")
	}
	// Escapes can be four bytes each: the bound is on the input bytes.
	bin := raw.Render(strings.Repeat("\x00", 1<<16))
	if len(bin.Lines[0]) > raw.MaxBulkBytes*4+16 {
		t.Errorf("binary bulk rendered %d bytes", len(bin.Lines[0]))
	}
}

func TestRAW3_RenderTextDrawsAnInfoReplyAsLines(t *testing.T) {
	got := raw.RenderText("# Server\r\nredis_version:7.4.1\r\n\r\n# Clients\r\nconnected_clients:1\r\n")
	want := []string{"# Server", "redis_version:7.4.1", "", "# Clients", "connected_clients:1"}
	if !reflect.DeepEqual(got.Lines, want) || got.Truncated {
		t.Errorf("lines = %q truncated=%v", got.Lines, got.Truncated)
	}
	if got := raw.RenderText("a\x1b[2Jb\x00").Lines; !reflect.DeepEqual(got, []string{`a\x1b[2Jb\x00`}) {
		t.Errorf("control bytes must be escaped: %q", got)
	}
	long := strings.Repeat("k:v\n", 1500)
	if got := raw.RenderText(long); !got.Truncated || len(got.Lines) != raw.MaxItems {
		t.Errorf("1,500 lines: truncated=%v lines=%d", got.Truncated, len(got.Lines))
	}
	if got := raw.RenderText(strings.Repeat("x", 1<<20)).Lines[0]; len(got) > raw.MaxBulkBytes+8 {
		t.Errorf("one line is %d bytes", len(got))
	}
}
