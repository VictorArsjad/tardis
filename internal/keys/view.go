package keys

import (
	"strings"

	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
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

// ttlTextShort is ttlText in minimal mode (MIN-5).
func (it item) ttlTextShort() string {
	if it.ttlKnown {
		return FormatTTLShort(it.ttl)
	}
	return "?"
}

// View draws exactly h lines of w cells. TYPE and TTL are as wide as the
// widest loaded row needs and KEY takes the rest. focused is whether this pane
// has the focus: an unfocused list draws its selection dim.
func (m Model) View(focused bool) string {
	ttlW := m.ttlW
	if m.minimal {
		ttlW = m.ttlShortW
	}
	kw := max(10, m.w-m.typeW-ttlW-4) // 3 gaps and a margin on the right
	line := func(prefix, name, typ, ttl string) string {
		return prefix + layout.Fit(name, kw) + " " + layout.Fit(typ, m.typeW) + " " + layout.Fit(ttl, ttlW)
	}
	lines := []string{m.styles().TableHead.Render(layout.Fit(line(" ", "KEY", "TYPE", "TTL"), m.w))}
	for i := m.top; i < min(len(m.items), m.top+m.rows()); i++ {
		it := m.items[i]
		prefix := " "
		if m.minimal && i == m.sel {
			prefix = "▌" // mockup (i): the selected row's mark in minimal mode, in addition to the highlight; ASCII mode maps it to | (theme.Finish)
		}
		ttl := it.ttlText()
		if m.minimal {
			ttl = it.ttlTextShort()
		}
		row := layout.Fit(line(prefix, layout.EscapeName(it.name), it.typeText(), ttl), m.w)
		if i == m.sel {
			if focused {
				row = m.styles().Sel.Render(row)
			} else {
				row = m.styles().DimSel.Render(row)
			}
		}
		lines = append(lines, row)
	}
	if m.done && len(m.items) == 0 {
		lines = append(lines, layout.Fit(" (no keys)", m.w))
	}
	return strings.Join(layout.Block(lines, m.w, m.h), "\n")
}
