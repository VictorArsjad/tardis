package keys

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/caps"
	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/theme"
)

const (
	// scanCount is the COUNT of every SCAN (KEYS-2).
	scanCount = 200
	// MaxKeys is how many keys the list holds in memory (KEYS-9).
	MaxKeys = 10000
	// maxEmptyPages bounds how many empty SCAN replies one load follows.
	maxEmptyPages = 100
)

// supported are the data types tardis can open (VIEW-1..8).
var supported = map[string]bool{"string": true, "hash": true, "list": true, "set": true, "zset": true, "stream": true}

// Supported reports whether tardis can open a key of type typ.
func Supported(typ string) bool { return supported[typ] }

// PageMsg is the result of loading one page.
type PageMsg struct {
	gen    int
	items  []item
	exact  exactResult // the first page's answer about an exact name (KEYS-11)
	cursor string
	err    error
	// canceled: the walk was stopped (ctrl-r, quit); sparse: it gave up after
	// maxEmptyPages empty pages and the user should press m.
	canceled, sparse bool
}

type item struct {
	name        string // raw bytes, what Redis is sent
	typ         string
	ttl         int64
	ttlKnown    bool
	unsupported bool
	typeFailed  bool // the server refused TYPE: typ is unknown, not missing
}

// scan is the state of one SCAN walk. restart starts a new walk and keeps the
// filter, so ctrl-r keeps it (KEYS-8).
type scan struct {
	filter    filter
	items     []item
	seen      map[string]struct{}
	cursor    string
	done      bool // SCAN returned cursor 0
	capped    bool
	typeW     int // widest TYPE text loaded, at least the header's
	ttlW      int // widest TTL text loaded, at least the header's
	ttlShortW int // widest short TTL text loaded (MIN-5), at least the header's
	loading   bool
	failed    bool               // the last page failed (Failed)
	gen       int                // bumped by restart so a stale page is dropped
	cancel    context.CancelFunc // stops the page in flight (restart, quit)
}

func newScan() scan {
	return scan{seen: map[string]struct{}{}, cursor: "0", typeW: len("TYPE"), ttlW: len("TTL"), ttlShortW: len("TTL")}
}

// restart begins a new walk from cursor 0 in a new generation.
func (s scan) restart() scan {
	if s.cancel != nil {
		s.cancel()
	}
	s.items, s.seen = nil, map[string]struct{}{}
	s.cursor = "0"
	s.done, s.capped, s.loading, s.failed = false, false, false, false
	s.typeW, s.ttlW, s.ttlShortW = len("TYPE"), len("TTL"), len("TTL")
	s.gen++
	return s
}

// bumpTTL widens both TTL columns (full and minimal forms) to fit it.
func (s *scan) bumpTTL(it item) {
	s.ttlW = max(s.ttlW, len([]rune(it.ttlText())))
	s.ttlShortW = max(s.ttlShortW, len([]rune(it.ttlTextShort())))
}

// add appends it to the list and widens the TYPE and TTL columns to fit it.
func (s *scan) add(it item) {
	s.items = append(s.items, it)
	s.typeW = max(s.typeW, len([]rune(it.typeText())))
	s.bumpTTL(it)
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
	filter filter
	room   int                 // how many more keys the list may take
	auto   bool                // background load, not caused by the user
	seen   map[string]struct{} // keys already listed; read only
	caps   *caps.Registry      // refused commands are left out; nil: none is
}

// Model is the keys list.
type Model struct {
	exec    executor.Executor
	sty     *theme.Styles  // colours and the selection look (WithStyles); nil: the default
	caps    *caps.Registry // what the server refused (WithCaps); nil: nothing
	minimal bool           // minimal mode (MIN-5, mockup i): short TTLs and the ▌ selection mark (WithMinimal)
	scan
	viewport
}

// New returns an empty list; give it a size with Resize and call Start to load
// the first page.
func New(exec executor.Executor) Model {
	return Model{exec: exec, scan: newScan()}
}

// WithStyles sets the look of the list: colours and the selection style. The
// root model builds the styles once and passes them down.
func (m Model) WithStyles(st theme.Styles) Model {
	m.sty = &st
	return m
}

// WithCaps gives the list the registry of refused commands: an EXISTS, TYPE or
// TTL the server refused is not sent again (CAP-1).
func (m Model) WithCaps(r *caps.Registry) Model {
	m.caps = r
	return m
}

// WithMinimal sets the layout mode the list draws in (MIN-5). The root app
// decides the mode once (from --minimal, z and the terminal height) and
// hands it down here through the screen layout; the list never asks the
// terminal itself.
func (m Model) WithMinimal(minimal bool) Model {
	m.minimal = minimal
	return m
}

// defaultStyles is the full look, for a list that was given none.
var defaultStyles = theme.Theme{}.Styles()

func (m Model) styles() theme.Styles {
	if m.sty == nil {
		return defaultStyles
	}
	return *m.sty
}

// Failed reports that the last page failed to load (so the list may be empty
// or short for that reason); the next good page clears it.
func (m Model) Failed() bool { return m.failed }

// Scanning reports whether a SCAN page is in flight (KEYS-12).
func (m Model) Scanning() bool { return m.loading }

// Resize sets the body size the list may draw in.
func (m Model) Resize(w, h int) Model {
	m.w, m.h = w, h
	// A taller window scrolls back rather than leave blank rows under the list.
	m.top = max(0, min(m.top, len(m.items)-m.rows()))
	m.viewport = m.viewport.ensureVisible()
	return m
}

// Start loads the first page. The page is Auto: the user did not ask for it.
func (m Model) Start() (Model, tea.Cmd) { return m.load(true) }

// Restart drops the loaded keys and starts a new walk from cursor 0, as a
// background load: the root model calls it when the database changes, and the
// command bar keeps showing what the user did (the SELECT).
func (m Model) Restart() (Model, tea.Cmd) { return m.rescan(true) }

// rescan starts a new walk from cursor 0 with the same filter and the
// selection at the top; auto marks the load as background.
func (m Model) rescan(auto bool) (Model, tea.Cmd) {
	m.scan = m.scan.restart()
	m.sel, m.top = 0, 0
	return m.load(auto)
}

// load starts a page; auto marks it as background, otherwise the user caused it.
func (m Model) load(auto bool) (Model, tea.Cmd) {
	var ctx context.Context
	ctx, m.cancel = context.WithCancel(context.Background())
	m.loading = true
	return m, loadPage(ctx, m.exec, scanReq{gen: m.gen, cursor: m.cursor, filter: m.filter, room: MaxKeys - len(m.items), auto: auto, seen: m.seen, caps: m.caps})
}

// Stop cancels the page in flight; the root model calls it on quit.
func (m Model) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
}

// notify asks the root model to show a flash (HELP-5): it owns the queue, and
// this package never draws one.
func notify(f flash.Message) tea.Cmd {
	return func() tea.Msg { return f }
}

func (m Model) Update(ev tea.Msg) (Model, tea.Cmd) {
	switch ev := ev.(type) {
	case PageMsg:
		return m.page(ev)
	}
	return m, nil
}

func (m Model) page(p PageMsg) (Model, tea.Cmd) {
	if p.gen != m.gen {
		return m, nil
	}
	m.loading = false
	m.Stop() // the page is in: release its context
	if p.canceled {
		return m, nil
	}
	if p.err != nil {
		m.failed = true
		if executor.Classify(p.err) != executor.FaultNone {
			return m, nil // a timeout or a lost connection: the root model's fault loop says so
		}
		return m, notify(msg.ScanFailed(p.err))
	}
	m.failed = false
	var flashes []tea.Cmd
	switch p.exact.kind {
	case exactPinned: // only a first page has one, so the list is empty
		m.seen[p.exact.it.name] = struct{}{}
		m.scan.add(p.exact.it)
	case exactMissing:
		flashes = append(flashes, notify(msg.KeyMissing(p.exact.it.name)))
	case exactWrongType:
		flashes = append(flashes, notify(msg.KeyWrongType(p.exact.it.name, p.exact.it.typ)))
	}
	for _, it := range p.items {
		if _, dup := m.seen[it.name]; dup {
			continue
		}
		if len(m.items) >= MaxKeys {
			break
		}
		m.seen[it.name] = struct{}{}
		m.scan.add(it)
	}
	m.cursor = p.cursor
	m.done = p.cursor == "0"
	switch {
	case p.sparse:
		flashes = append(flashes, notify(msg.SparseStretch()))
	case !m.done && len(m.items) >= MaxKeys:
		m.capped = true
		flashes = append(flashes, notify(msg.Capped()))
	}
	return m, tea.Batch(flashes...)
}

// Entry is what the list knows about one key, for a view that opens it.
type Entry struct {
	Name     string // raw bytes, what Redis is sent
	Type     string // data type, "" while unknown
	TTL      int64
	TTLKnown bool
}

// Open is the Enter key: the selected key as an Entry the value view can
// open. It is the one place that decides what opens: a key of an unsupported
// type does not (ok is false) and the command flashes why; an empty list opens
// nothing and says nothing.
func (m Model) Open() (e Entry, ok bool, cmd tea.Cmd) {
	it, has := m.current()
	switch {
	case !has:
		return Entry{}, false, nil
	case it.unsupported:
		return Entry{}, false, notify(msg.Unsupported(it.name))
	}
	return Entry{it.name, it.typ, it.ttl, it.ttlKnown}, true, nil
}

// current is the selected item, if the list has one.
func (m Model) current() (item, bool) {
	if m.sel < 0 || m.sel >= len(m.items) {
		return item{}, false
	}
	return m.items[m.sel], true
}

// Act applies an action of the keys list view. The root model routes keys to
// actions through the keymap; Open and the prompt actions are the root's.
func (m Model) Act(a keymap.Action) (Model, tea.Cmd) {
	switch a {
	case keymap.MoveDown:
		m.sel++
	case keymap.MoveUp:
		m.sel--
	case keymap.Top:
		m.sel = 0
	case keymap.Bottom:
		m.sel = len(m.items) - 1
	case keymap.LoadMore:
		switch {
		case m.capped:
			return m, notify(msg.Capped())
		case m.loading || m.done:
			return m, nil
		}
		return m.load(false)
	case keymap.ClearFilter:
		if m.filter.raw == "" {
			return m, nil
		}
		return m.ClearFilter()
	case keymap.Refresh:
		return m.rescan(false)
	default:
		return m, nil
	}
	m.sel = max(0, min(m.sel, len(m.items)-1))
	m.viewport = m.viewport.ensureVisible()
	return m, nil
}
