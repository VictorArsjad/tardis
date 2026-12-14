package guard

import (
	"fmt"
	"strings"
)

// InfoState is what COMMAND INFO told about a command name.
type InfoState int

const (
	// InfoOK: the server described the command; Write and Subs hold what it said.
	InfoOK InfoState = iota
	// InfoUnknown: the server does not have the command (RAW-8: a write).
	InfoUnknown
	// InfoUnavailable: the call failed or the reply was not understood; the
	// built-in tables decide.
	InfoUnavailable
)

// Info is the write flag of a command, from COMMAND INFO (RAW-8).
type Info struct {
	State InfoState
	Write bool // the `write` flag
	// Subs maps a subcommand (lower case) to its own `write` flag, for the
	// containers of Redis 7 (XGROUP, OBJECT, ...); nil for a plain command.
	Subs map[string]bool
}

// ParseInfo reads the reply to `COMMAND INFO name`: a one-element array whose
// element is [name, arity, flags, first, last, step, acl-categories, tips,
// key-specs, subcommands], or a nil element when the server has no such command.
// Flags are an array over RESP2 and a set over RESP3.
func ParseInfo(reply any) Info {
	list, ok := reply.([]any)
	if !ok || len(list) != 1 {
		return Info{State: InfoUnavailable}
	}
	if list[0] == nil {
		return Info{State: InfoUnknown}
	}
	w, subs, ok := entry(list[0])
	if !ok {
		return Info{State: InfoUnavailable}
	}
	return Info{State: InfoOK, Write: w, Subs: subs}
}

// entry reads one command's description: its write flag and, when it has any,
// its subcommands' flags by name.
func entry(v any) (write bool, subs map[string]bool, ok bool) {
	e, isList := v.([]any)
	if !isList || len(e) < 3 {
		return false, nil, false
	}
	for _, f := range flagNames(e[2]) {
		if strings.EqualFold(f, "write") {
			write = true
		}
	}
	if len(e) > 9 {
		if kids, isList := e[9].([]any); isList {
			for _, k := range kids {
				w, _, ok := entry(k)
				name := ""
				if ke, isList := k.([]any); isList && len(ke) > 0 {
					name = strings.ToLower(fmt.Sprint(ke[0]))
				}
				if _, sub, found := strings.Cut(name, "|"); ok && found {
					if subs == nil {
						subs = map[string]bool{}
					}
					subs[sub] = w
				}
			}
		}
	}
	return write, subs, true
}

func flagNames(v any) []string {
	var out []string
	switch f := v.(type) {
	case []any:
		for _, x := range f {
			out = append(out, fmt.Sprint(x))
		}
	case map[any]struct{}:
		for x := range f {
			out = append(out, fmt.Sprint(x))
		}
	case map[any]any:
		for x := range f {
			out = append(out, fmt.Sprint(x))
		}
	}
	return out
}

// isWrite reports whether the command changes data. A name the server has not
// been asked about yet gives a NeedInfo verdict instead.
func (g Guard) isWrite(name string, args []string) (bool, Verdict) {
	if alwaysWrite(name) {
		return true, Verdict{}
	}
	lower := strings.ToLower(name)
	in, ok := g.Info[lower]
	if !ok {
		return false, Verdict{Kind: NeedInfo, Lookup: lower}
	}
	switch in.State {
	case InfoUnknown:
		return true, Verdict{}
	case InfoOK:
		if len(in.Subs) > 0 && len(args) > 1 {
			w, found := in.Subs[strings.ToLower(args[1])]
			return w || !found, Verdict{} // a subcommand the server did not list is new: a write
		}
		return in.Write, Verdict{}
	}
	return builtinWrite(name, args), Verdict{}
}
