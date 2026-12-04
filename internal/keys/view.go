package keys

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
)

var (
	headStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("241"))
	selStyle  = lipgloss.NewStyle().Reverse(true)
	dimSel    = lipgloss.NewStyle().Reverse(true).Faint(true)
)

// typeText and ttlText are what the row shows in those columns.
func (it item) typeText() string {
	switch {
	case it.unsupported:
		return msg.UnsupportedLabel
	case it.typ == "":
		return "?"
	}
	return it.typ
}

func (it item) ttlText() string {
	if it.ttlKnown {
		return FormatTTL(it.ttl)
	}
	return "?"
}

// View draws exactly h lines of w cells. TYPE and TTL are as wide as the
// widest loaded row needs and KEY takes the rest. focused is whether this pane
// has the focus: an unfocused list draws its selection dim.
func (m Model) View(focused bool) string {
	kw := max(10, m.w-m.typeW-m.ttlW-4) // 3 gaps and a margin on the right
	line := func(name, typ, ttl string) string {
		return " " + layout.Fit(name, kw) + " " + layout.Fit(typ, m.typeW) + " " + layout.Fit(ttl, m.ttlW)
	}
	lines := []string{headStyle.Render(layout.Fit(line("KEY", "TYPE", "TTL"), m.w))}
	for i := m.top; i < min(len(m.items), m.top+m.rows()); i++ {
		it := m.items[i]
		row := layout.Fit(line(layout.EscapeName(it.name), it.typeText(), it.ttlText()), m.w)
		if i == m.sel {
			if focused {
				row = selStyle.Render(row)
			} else {
				row = dimSel.Render(row)
			}
		}
		lines = append(lines, row)
	}
	if m.done && len(m.items) == 0 {
		lines = append(lines, layout.Fit(" (no keys)", m.w))
	}
	return strings.Join(layout.Block(lines, m.w, m.h), "\n")
}
