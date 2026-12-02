package keys

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// filter is what the user typed after "/", split into what SCAN needs.
//
// Syntax: whitespace-separated terms. A term "type:<t>" sets the TYPE
// (KEYS-6; the last one wins; a bare "type:" is ignored). The other terms,
// joined by one space, are the pattern. A pattern with a glob character is
// sent to MATCH as is; any other is wrapped as "*pattern*" (KEYS-4). The glob
// characters are `*`, `?`, `[` and `\`: Redis reads `\` as the escape, so a
// pattern holding one is a glob and goes through unchanged. A pattern with no
// glob character is also an exact key name, so EXISTS asks about it first
// (KEYS-11).
type filter struct {
	raw     string // as typed, shown back to the user
	pattern string // the terms that are not type:
	typ     string
}

func parseFilter(raw string) filter {
	f := filter{raw: raw}
	var rest []string
	for _, term := range strings.Fields(raw) {
		if v, ok := strings.CutPrefix(term, "type:"); ok {
			if v != "" {
				f.typ = v
			}
			continue
		}
		rest = append(rest, term)
	}
	f.pattern = strings.Join(rest, " ")
	return f
}

func (f filter) hasGlob() bool { return strings.ContainsAny(f.pattern, `*?[\`) }

// match is the MATCH argument, empty when there is no pattern.
func (f filter) match() string {
	switch {
	case f.pattern == "", f.hasGlob():
		return f.pattern
	}
	return "*" + f.pattern + "*"
}

// exact is the key name EXISTS is asked about, empty when the filter is not
// one plain name.
func (f filter) exact() string {
	if f.pattern == "" || f.hasGlob() {
		return ""
	}
	return f.pattern
}

// scanArgs builds a SCAN command for cursor.
func (f filter) scanArgs(cursor string) []any {
	args := []any{"SCAN", cursor}
	if mt := f.match(); mt != "" {
		args = append(args, "MATCH", mt)
	}
	args = append(args, "COUNT", scanCount)
	if f.typ != "" {
		args = append(args, "TYPE", f.typ)
	}
	return args
}

// Filter is the filter text as the user typed it, "" when there is none.
func (m Model) Filter() string { return m.filter.raw }

// SetFilter applies text as the filter and restarts the list from cursor 0
// (an empty text clears it). The returned command loads the first page.
func (m Model) SetFilter(text string) (Model, tea.Cmd) {
	m.scan = m.scan.restart()
	m.filter = parseFilter(strings.TrimSpace(text))
	m.sel, m.top = 0, 0
	return m.load(false)
}

// ClearFilter drops the filter and restarts the unfiltered scan.
func (m Model) ClearFilter() (Model, tea.Cmd) { return m.SetFilter("") }
