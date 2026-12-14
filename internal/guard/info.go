package guard

import (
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
	// Blocking: the `blocking` flag (Redis 6.2 and later).
	Blocking bool
	// Subs maps a subcommand (lower case) to its own `write` flag, for the
	// containers of Redis 7 (XGROUP, OBJECT, ...); nil for a plain command.
	Subs map[string]bool
}

// ParseInfo reads the reply to `COMMAND INFO name`: a one-element array whose
// element is [name, arity, flags, first, last, step, acl-categories, tips,
// key-specs, subcommands], or a nil element when the server has no such command.
//
// The shapes are those go-redis v9.23 returns for a RESP2 connection (what tardis
// dials; checked against a real RESP2 stream in info_net_test.go): the reply is
// []any, status replies such as the flag names are string, integers are int64,
// and a nil element is nil. Flags are an array on RESP2 and a set on RESP3 (also
// []any, or map[any]struct{} / map[any]any from other clients). Anything else is
// not understood, and an answer that is not understood is InfoUnavailable, never
// "no write flag": the built-in tables then decide.
func ParseInfo(reply any) Info {
	list, ok := reply.([]any)
	if !ok || len(list) != 1 {
		return Info{State: InfoUnavailable}
	}
	if list[0] == nil {
		return Info{State: InfoUnknown}
	}
	e, ok := entry(list[0])
	if !ok {
		return Info{State: InfoUnavailable}
	}
	return Info{State: InfoOK, Write: e.write, Blocking: e.blocking, Subs: e.subs}
}

type parsed struct {
	write, blocking bool
	subs            map[string]bool
}

// entry reads one command's description: its flags and, when it has any, its
// subcommands' write flags by name. ok is false when any part is not understood.
func entry(v any) (p parsed, ok bool) {
	e, isList := v.([]any)
	if !isList || len(e) < 3 {
		return p, false
	}
	flags, ok := flagNames(e[2])
	if !ok {
		return p, false
	}
	for _, f := range flags {
		switch strings.ToLower(f) {
		case "write":
			p.write = true
		case "blocking":
			p.blocking = true
		}
	}
	if len(e) > 9 {
		kids, isList := e[9].([]any)
		if !isList {
			return p, false
		}
		for _, k := range kids {
			kp, ok := entry(k)
			name, isName := subName(k)
			if !ok || !isName {
				return p, false
			}
			if p.subs == nil {
				p.subs = map[string]bool{}
			}
			p.subs[name] = kp.write
		}
	}
	return p, true
}

// subName is the part after "|" of a subcommand entry's name (xgroup|create).
func subName(k any) (string, bool) {
	ke, isList := k.([]any)
	if !isList || len(ke) == 0 {
		return "", false
	}
	full, isStr := ke[0].(string)
	_, sub, found := strings.Cut(strings.ToLower(full), "|")
	return sub, isStr && found
}

func flagNames(v any) ([]string, bool) {
	var out []string
	add := func(x any) bool {
		s, ok := x.(string)
		out = append(out, s)
		return ok
	}
	switch f := v.(type) {
	case []any:
		for _, x := range f {
			if !add(x) {
				return nil, false
			}
		}
	case map[any]struct{}:
		for x := range f {
			if !add(x) {
				return nil, false
			}
		}
	case map[any]any:
		for x := range f {
			if !add(x) {
				return nil, false
			}
		}
	default:
		return nil, false
	}
	return out, true
}

// isWrite reports whether the command changes data. A name the server has not
// been asked about yet gives a NeedInfo verdict instead.
//
// The server may promote a command to a write; it never demotes one that the
// built-in list knows as a write (a proxy or a flag we misread must not turn
// SET into a read), so those need no lookup at all.
func (g Guard) isWrite(name string, args []string) (bool, Verdict) {
	if writes[name] || sideEffects[name] {
		return true, Verdict{}
	}
	if _, container := containerReads[name]; container && builtinWrite(name, args) {
		return true, Verdict{} // a subcommand the list does not know as a read: a write, whatever the server says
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
