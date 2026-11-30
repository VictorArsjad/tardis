package keys

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
)

const (
	// scanCount is the COUNT of every SCAN (KEYS-2).
	scanCount = 200
	// MaxKeys is how many keys the list holds in memory (KEYS-9).
	MaxKeys = 10000
	// maxEmptyPages bounds how many empty SCAN replies one load follows.
	maxEmptyPages = 100

	unsupportedLabel = "unsupported type"
	typeW, ttlW      = 16, 16
)

// CappedText is the flash shown when the list reaches MaxKeys.
const CappedText = "list capped, narrow your filter"

// supported are the data types tardis can open (VIEW-1..8).
var supported = map[string]bool{"string": true, "hash": true, "list": true, "set": true, "zset": true, "stream": true}

var (
	headStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("241"))
	selStyle  = lipgloss.NewStyle().Reverse(true)
)

// FlashMsg asks the root model to show a short message. Whoever owns the
// flash queue (ticket 05) consumes it; this package never draws it.
type FlashMsg struct{ Text string }

// PageMsg is the result of loading one page.
type PageMsg struct {
	gen    int
	items  []item
	cursor string
	err    error
}

type item struct {
	name        string // raw bytes, what Redis is sent
	typ         string
	ttl         int64
	ttlKnown    bool
	unsupported bool
}

// scan is the state of one SCAN walk. restart starts a new walk and keeps
// everything else (ticket 07 adds the filter here), so ctrl-r keeps the filter.
type scan struct {
	items   []item
	seen    map[string]struct{}
	cursor  string
	done    bool // SCAN returned cursor 0
	capped  bool
	loading bool
	loaded  bool // at least one page arrived
	gen     int  // bumped by restart so a stale page is dropped
}

func newScan() scan { return scan{seen: map[string]struct{}{}, cursor: "0"} }

// restart begins a new walk from cursor 0 in a new generation.
func (s scan) restart() scan {
	s.items, s.seen = nil, map[string]struct{}{}
	s.cursor = "0"
	s.done, s.capped, s.loading, s.loaded = false, false, false, false
	s.gen++
	return s
}

// viewport is the selection and the window onto the items.
type viewport struct {
	sel, top int
	w, h     int
}

func (v viewport) rows() int { return max(1, v.h-1) }

func (v viewport) ensureVisible() viewport {
	if v.sel < v.top {
		v.top = v.sel
	}
	if v.sel >= v.top+v.rows() {
		v.top = v.sel - v.rows() + 1
	}
	v.top = max(0, v.top)
	return v
}

// scanReq is one page to load.
type scanReq struct {
	gen    int
	cursor string
	room   int  // how many more keys the list may take
	auto   bool // background load, not caused by the user
}

// Model is the keys list.
type Model struct {
	exec executor.Executor
	scan
	viewport
}

// New returns an empty list; call Start to load the first page.
func New(exec executor.Executor) Model {
	return Model{exec: exec, scan: newScan(), viewport: viewport{w: 78, h: 19}}
}

// Resize sets the body size the list may draw in.
func (m Model) Resize(w, h int) Model {
	m.w, m.h = w, h
	m.viewport = m.viewport.ensureVisible()
	return m
}

// Start loads the first page. The page is Auto: the user did not ask for it.
func (m Model) Start() (Model, tea.Cmd) { return m.load(true) }

// load starts a page; auto marks it as background, otherwise the user caused it.
func (m Model) load(auto bool) (Model, tea.Cmd) {
	m.loading = true
	return m, loadPage(m.exec, scanReq{gen: m.gen, cursor: m.cursor, room: MaxKeys - len(m.items), auto: auto})
}

func flash(text string) tea.Cmd { return func() tea.Msg { return FlashMsg{text} } }

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case PageMsg:
		return m.page(msg)
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m Model) page(p PageMsg) (Model, tea.Cmd) {
	if p.gen != m.gen {
		return m, nil
	}
	m.loading = false
	if p.err != nil {
		return m, flash("SCAN failed: " + p.err.Error())
	}
	m.loaded = true
	for _, it := range p.items {
		if _, dup := m.seen[it.name]; dup {
			continue
		}
		if len(m.items) >= MaxKeys {
			break
		}
		m.seen[it.name] = struct{}{}
		m.items = append(m.items, it)
	}
	m.cursor = p.cursor
	m.done = p.cursor == "0"
	if !m.done && len(m.items) >= MaxKeys {
		m.capped = true
		return m, flash(CappedText)
	}
	return m, nil
}

func (m Model) key(k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "j", "down":
		m.sel++
	case "k", "up":
		m.sel--
	case "g":
		m.sel = 0
	case "G":
		m.sel = len(m.items) - 1
	case "m":
		switch {
		case m.capped:
			return m, flash(CappedText)
		case m.loading || m.done:
			return m, nil
		}
		return m.load(false)
	case "ctrl+r":
		m.scan = m.scan.restart()
		m.sel, m.top = 0, 0
		return m.load(false)
	case "enter":
		if m.sel >= 0 && m.sel < len(m.items) && m.items[m.sel].unsupported {
			return m, flash(fmt.Sprintf("%s has an unsupported type; tardis cannot open it", EscapeName(m.items[m.sel].name)))
		}
		return m, nil
	default:
		return m, nil
	}
	m.sel = max(0, min(m.sel, len(m.items)-1))
	m.viewport = m.viewport.ensureVisible()
	return m, nil
}

// View draws exactly h lines of w cells.
func (m Model) View() string {
	kw := max(10, m.w-typeW-ttlW-3)
	line := func(name, typ, ttl string) string {
		return " " + pad(name, kw) + " " + pad(typ, typeW) + " " + pad(ttl, ttlW)
	}
	lines := []string{headStyle.Render(pad(line("KEY", "TYPE", "TTL"), m.w))}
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

// loadPage runs one SCAN, then one pipeline of TYPE and TTL for its keys
// (KEYS-3), then, for string keys only, one GETRANGE to tell a HyperLogLog
// from a plain string. room caps how many keys are looked up.
func loadPage(ex executor.Executor, req scanReq) tea.Cmd {
	gen, cursor, room, auto := req.gen, req.cursor, req.room, req.auto
	return func() tea.Msg {
		ctx := context.Background()
		var names []string
		for range maxEmptyPages {
			res := ex.Do(ctx, executor.Cmd{Args: []any{"SCAN", cursor, "COUNT", scanCount}, Auto: auto})
			if res.Err != nil {
				return PageMsg{gen: gen, err: res.Err}
			}
			next, got, err := parseScan(res.Value)
			if err != nil {
				return PageMsg{gen: gen, err: err}
			}
			cursor, names = next, got
			if len(names) > 0 || cursor == "0" {
				break
			}
		}
		if len(names) > room {
			names = names[:max(0, room)]
		}
		return PageMsg{gen: gen, cursor: cursor, items: describe(ctx, ex, names)}
	}
}

func parseScan(v any) (cursor string, names []string, err error) {
	top, ok := v.([]any)
	if !ok || len(top) != 2 {
		return "", nil, fmt.Errorf("unexpected SCAN reply %v", v)
	}
	cursor = fmt.Sprint(top[0])
	switch ks := top[1].(type) {
	case []any:
		for _, k := range ks {
			names = append(names, fmt.Sprint(k))
		}
	case []string:
		names = ks
	default:
		return "", nil, fmt.Errorf("unexpected SCAN keys %v", top[1])
	}
	return cursor, names, nil
}

func describe(ctx context.Context, ex executor.Executor, names []string) []item {
	if len(names) == 0 {
		return nil
	}
	cmds := make([]executor.Cmd, 0, 2*len(names))
	for _, n := range names {
		cmds = append(cmds, executor.Cmd{Args: []any{"TYPE", n}, Auto: true}, executor.Cmd{Args: []any{"TTL", n}, Auto: true})
	}
	res := ex.Pipeline(ctx, cmds)
	items := make([]item, len(names))
	var strs []int
	for i, n := range names {
		it := item{name: n}
		if r := res[2*i]; r.Err == nil {
			it.typ = fmt.Sprint(r.Value)
			it.unsupported = !supported[it.typ]
		}
		if r := res[2*i+1]; r.Err == nil {
			if secs, ok := r.Value.(int64); ok {
				it.ttl, it.ttlKnown = secs, true
			}
		}
		if it.typ == "string" {
			strs = append(strs, i)
		}
		items[i] = it
	}
	if len(strs) > 0 {
		probe := make([]executor.Cmd, len(strs))
		for j, i := range strs {
			probe[j] = executor.Cmd{Args: []any{"GETRANGE", names[i], 0, 3}, Auto: true}
		}
		for j, r := range ex.Pipeline(ctx, probe) {
			if r.Err == nil && fmt.Sprint(r.Value) == "HYLL" {
				items[strs[j]].unsupported = true
			}
		}
	}
	return items
}
