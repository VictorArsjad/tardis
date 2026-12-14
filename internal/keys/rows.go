package keys

import "slices"

// The row edits of a write (EDIT-11): the root model calls them once Redis
// has accepted the command, so the list matches the server without a rescan.

// Selected is the selected row as an Entry, whatever its type: unlike Open it
// also gives a key tardis cannot view, which can still be deleted or renamed.
func (m Model) Selected() (Entry, bool) {
	it, ok := m.current()
	if !ok {
		return Entry{}, false
	}
	return Entry{it.name, it.typ, it.ttl, it.ttlKnown}, true
}

func (m Model) index(name string) int {
	return slices.IndexFunc(m.items, func(it item) bool { return it.name == name })
}

// Remove drops the row of name. The selection stays on the same index, which
// is the next row, or moves up when the last row went.
func (m Model) Remove(name string) Model {
	i := m.index(name)
	if i < 0 {
		return m
	}
	m.items = slices.Delete(slices.Clone(m.items), i, i+1)
	m.seen = withoutKey(m.seen, name)
	if i < m.sel {
		m.sel--
	}
	m.sel = max(0, min(m.sel, len(m.items)-1))
	m.top = max(0, min(m.top, len(m.items)-m.rows()))
	m.viewport = m.viewport.ensureVisible()
	return m
}

// SetTTL shows ttl (seconds, as TTL answers) on the row of name.
func (m Model) SetTTL(name string, ttl int64) Model {
	i := m.index(name)
	if i < 0 {
		return m
	}
	m.items = slices.Clone(m.items)
	m.items[i].ttl, m.items[i].ttlKnown = ttl, true
	m.scan.ttlW = max(m.scan.ttlW, len([]rune(m.items[i].ttlText())))
	m.scan.ttlShortW = max(m.scan.ttlShortW, len([]rune(m.items[i].ttlTextShort())))
	return m
}

// Rename gives the row of old the name to and the type and TTL Redis answers
// for it. A row that already had that name was overwritten and goes.
func (m Model) Rename(old, to, typ string, ttl int64) Model {
	i := m.index(old)
	if i < 0 {
		return m
	}
	m = m.Remove(to) // the key RENAME overwrote; it may sit above or below old
	i = m.index(old)
	m.items = slices.Clone(m.items)
	m.items[i] = item{name: to, typ: typ, ttl: ttl, ttlKnown: true, unsupported: !Supported(typ)}
	m.seen = withoutKey(m.seen, old)
	m.seen[to] = struct{}{}
	m.scan.typeW = max(m.scan.typeW, len([]rune(m.items[i].typeText())))
	m.scan.ttlW = max(m.scan.ttlW, len([]rune(m.items[i].ttlText())))
	m.scan.ttlShortW = max(m.scan.ttlShortW, len([]rune(m.items[i].ttlTextShort())))
	return m
}

// withoutKey is seen without name. A copy: earlier copies of the Model share
// the map they had and must not see the change.
func withoutKey(seen map[string]struct{}, name string) map[string]struct{} {
	out := make(map[string]struct{}, len(seen))
	for k := range seen {
		if k != name {
			out[k] = struct{}{}
		}
	}
	return out
}
