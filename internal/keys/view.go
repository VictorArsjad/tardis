package keys

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	headStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("241"))
	selStyle  = lipgloss.NewStyle().Reverse(true)
)

// View draws exactly h lines of w cells.
func (m Model) View() string {
	kw := max(10, m.w-typeW-ttlW-3)
	line := func(name, typ, ttl string) string {
		return " " + pad(name, kw) + " " + pad(typ, typeW) + " " + pad(ttl, ttlW)
	}
	head := pad(line("KEY", "TYPE", "TTL"), m.w)
	if m.loading {
		const note = " scanning…"
		head = ansi.Truncate(head, m.w-ansi.StringWidth(note), "") + note
	}
	lines := []string{headStyle.Render(head)}
	for i := m.top; i < min(len(m.items), m.top+m.rows()); i++ {
		it := m.items[i]
		typ, ttl := it.typ, "?"
		if it.unsupported {
			typ = unsupportedLabel
		}
		if typ == "" {
			typ = "?"
		}
		if it.ttlKnown {
			ttl = FormatTTL(it.ttl)
		}
		row := pad(line(EscapeName(it.name), typ, ttl), m.w)
		if i == m.sel {
			row = selStyle.Render(row)
		}
		lines = append(lines, row)
	}
	if m.loaded && len(m.items) == 0 {
		lines = append(lines, pad(" (no keys)", m.w))
	}
	for len(lines) < m.h {
		lines = append(lines, strings.Repeat(" ", m.w))
	}
	return strings.Join(lines[:m.h], "\n")
}

// pad cuts s to w cells (with an ellipsis) or pads it with spaces.
func pad(s string, w int) string {
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}
