package testkit

// Glob reports whether name matches the SCAN MATCH pattern, with the semantics
// of Redis' stringmatchlen: `*` any run of bytes, `?` any one byte,
// `[abc]`, `[a-z]` (either order) and `[^a]` sets, and `\` takes the next
// byte literally (inside and outside a set). It works on bytes, so names that
// are not UTF-8 match as Redis matches them. An empty name only matches an
// empty pattern, as in Redis.
func Glob(pattern, name string) bool {
	p, s := 0, 0
	for p < len(pattern) && s < len(name) {
		switch pattern[p] {
		case '*':
			for p+1 < len(pattern) && pattern[p+1] == '*' {
				p++
			}
			if p+1 == len(pattern) {
				return true
			}
			for ; s < len(name); s++ {
				if Glob(pattern[p+1:], name[s:]) {
					return true
				}
			}
			return false
		case '?':
			s++
		case '[':
			ok, end := matchSet(pattern, p+1, name[s])
			if !ok {
				return false
			}
			p = end
			s++
		case '\\':
			if p+1 < len(pattern) {
				p++
			}
			fallthrough
		default:
			if pattern[p] != name[s] {
				return false
			}
			s++
		}
		p++
		if s == len(name) {
			for p < len(pattern) && pattern[p] == '*' {
				p++
			}
			break
		}
	}
	return p == len(pattern) && s == len(name)
}

// matchSet matches c against the set that starts at pat[i] (just after the
// `[`). It returns the result and the index of the set's closing `]`, or of the
// pattern's last byte when the bracket is never closed.
func matchSet(pat string, i int, c byte) (matched bool, end int) {
	not := i < len(pat) && pat[i] == '^'
	if not {
		i++
	}
	for {
		switch {
		case i < len(pat)-1 && pat[i] == '\\':
			i++
			matched = matched || pat[i] == c
		case i >= len(pat):
			return matched != not, len(pat) - 1
		case pat[i] == ']':
			return matched != not, i
		case i+2 < len(pat) && pat[i+1] == '-':
			lo, hi := pat[i], pat[i+2]
			if lo > hi {
				lo, hi = hi, lo
			}
			i += 2
			matched = matched || c >= lo && c <= hi
		default:
			matched = matched || pat[i] == c
		}
		i++
	}
}
