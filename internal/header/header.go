package header

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/layout"
)

// State is what the header knows: the last good values and whether the last
// refresh failed (HEAD-3).
type State struct {
	Info  Info
	Keys  string // DBSIZE; empty when missing or malformed, drawn as "-"
	Stale bool
}

// Apply folds the INFO and DBSIZE results of one refresh into a new State.
// If either failed, the old values stay, the state is marked stale and the
// error is returned for a flash message.
func (s State) Apply(info, dbsize executor.Result) (State, error) {
	return s.ApplyParts(&info, &dbsize)
}

// ApplyParts is Apply for a refresh that may have left a part out: a nil part
// was not asked for because the server does not serve it (CAP-3), and a part
// the server answered as not served (Record.Denied) counts the same. Such a
// part keeps showing "-": it is not a failed refresh, so it makes neither a
// stale mark nor an error.
func (s State) ApplyParts(info, dbsize *executor.Result) (State, error) {
	served := func(r *executor.Result) bool { return r != nil && !r.Record.Denied() }
	if served(info) && info.Err != nil {
		s.Stale = true
		return s, fmt.Errorf("INFO: %w", info.Err)
	}
	if served(dbsize) && dbsize.Err != nil {
		s.Stale = true
		return s, fmt.Errorf("DBSIZE: %w", dbsize.Err)
	}
	s.Stale = false
	if served(info) {
		text, _ := info.Value.(string)
		s.Info = ParseInfo(text)
	}
	if served(dbsize) {
		s.Keys = ""
		if n, ok := dbsize.Value.(int64); ok { // go-redis returns RESP integers as int64
			s.Keys = strconv.FormatInt(n, 10)
		}
	}
	return s, nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// View draws the instance part of the one-line header: no padding, no width, no
// stale mark (the app draws that from Stale). lock is the read-only padlock
// (" 🔒" or " [RO]"; HEAD-4), drawn right after db<N>; empty in normal mode.
func (s State) View(addr string, db int, lock string) string {
	server := dash(strings.TrimSpace(s.Info.Server + " " + s.Info.Version))
	return fmt.Sprintf(" %s  db%d%s  %s  %s  keys %s  mem %s  clients %s",
		addr, db, lock, server, dash(s.Info.Role), dash(s.Keys), dash(s.Info.Memory), dash(s.Info.Clients))
}

// columnGap is the number of columns between the two header columns.
const columnGap = 4

// Columns are the two labelled columns of the header, one string per row:
// Server, Version, Role; then Keys, Memory, Clients. Labels are padded so the
// values line up. Each row of the first column starts with one space. lock
// (HEAD-4) follows db<N> on the Server row, before the columns are joined, so
// its width (the padlock is 2 cells) pads the other rows and the second
// column stays aligned.
func (s State) Columns(addr string, db int, lock string) (first, second []string) {
	first = []string{
		" " + label("Server:") + fmt.Sprintf("%s db%d%s", addr, db, lock),
		" " + label("Version:") + dash(strings.TrimSpace(s.Info.Server+" "+s.Info.Version)),
		" " + label("Role:") + dash(s.Info.Role),
	}
	second = []string{
		label("Keys:") + dash(s.Keys),
		label("Memory:") + dash(s.Info.Memory),
		label("Clients:") + dash(s.Info.Clients),
	}
	return first, second
}

// Rows joins Columns into screen rows, aligned by screen columns. When they are
// wider than width, only the first column (the address side) is cut, with an
// ellipsis, so the values in the second stay whole. If width cannot hold even
// the second column, the rows are still wider than width.
func (s State) Rows(addr string, db int, width int, lock string) []string {
	first, second := s.Columns(addr, db, lock)
	if layout.MaxWidth(first)+columnGap+layout.MaxWidth(second) > width {
		room := max(width-columnGap-layout.MaxWidth(second), 0)
		for i, row := range first {
			first[i] = ansi.Truncate(row, room, "…")
		}
	}
	return layout.JoinBlocks(first, second, layout.MaxWidth(first)+columnGap+layout.MaxWidth(second), columnGap)
}

// label pads a label so the values line up ("Version:" is the longest).
func label(l string) string { return fmt.Sprintf("%-9s", l) }
