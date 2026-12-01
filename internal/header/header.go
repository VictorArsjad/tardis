package header

import (
	"fmt"
	"strconv"
	"strings"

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
	if info.Err != nil {
		s.Stale = true
		return s, fmt.Errorf("INFO: %w", info.Err)
	}
	if dbsize.Err != nil {
		s.Stale = true
		return s, fmt.Errorf("DBSIZE: %w", dbsize.Err)
	}
	text, _ := info.Value.(string)
	keys := ""
	if n, ok := dbsize.Value.(int64); ok { // go-redis returns RESP integers as int64
		keys = strconv.FormatInt(n, 10)
	}
	return State{Info: ParseInfo(text), Keys: keys}, nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// View draws the instance part of the header line: no padding, no width. The
// caller joins it with the flash (see layout.JoinEnds).
func (s State) View(addr string, db int) string {
	server := dash(strings.TrimSpace(s.Info.Server + " " + s.Info.Version))
	left := fmt.Sprintf(" %s  db%d  %s  %s  keys %s  mem %s  clients %s",
		addr, db, server, dash(s.Info.Role), dash(s.Keys), dash(s.Info.Memory), dash(s.Info.Clients))
	if s.Stale {
		left += " (stale)"
	}
	return left
}

// columnGap is the number of columns between the two header columns.
const columnGap = 4

// Columns are the two labelled columns of the header, one string per row:
// Server, Version, Role; then Keys, Memory, Clients. Labels are padded so the
// values line up. Each row of the first column starts with one space.
func (s State) Columns(addr string, db int) (first, second []string) {
	first = []string{
		" " + label("Server:") + fmt.Sprintf("%s db%d", addr, db),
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

// Rows joins Columns into screen rows, aligned by screen columns.
func (s State) Rows(addr string, db int) []string {
	first, second := s.Columns(addr, db)
	return layout.JoinBlocks(first, second, layout.MaxWidth(first)+columnGap+layout.MaxWidth(second), columnGap)
}

// label pads a label so the values line up ("Version:" is the longest).
func label(l string) string { return fmt.Sprintf("%-9s", l) }
