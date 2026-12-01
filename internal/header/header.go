package header

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/VictorArsjad/tardis/internal/executor"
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

// Rows is the 3-line layout: two aligned, labelled columns (Server, Version,
// Role; then Keys, Memory, Clients). Each row starts with one space and has
// no trailing padding.
func (s State) Rows(addr string, db int) []string {
	col1 := []string{
		label("Server:") + fmt.Sprintf("%s db%d", addr, db),
		label("Version:") + dash(strings.TrimSpace(s.Info.Server+" "+s.Info.Version)),
		label("Role:") + dash(s.Info.Role),
	}
	col2 := []string{
		label("Keys:") + dash(s.Keys),
		label("Memory:") + dash(s.Info.Memory),
		label("Clients:") + dash(s.Info.Clients),
	}
	w := 0
	for _, c := range col1 {
		w = max(w, utf8.RuneCountInString(c))
	}
	rows := make([]string, 3)
	for i := range rows {
		pad := strings.Repeat(" ", w-utf8.RuneCountInString(col1[i])+4)
		rows[i] = " " + col1[i] + pad + col2[i]
	}
	return rows
}

// label pads a label so the values line up ("Version:" is the longest).
func label(l string) string { return fmt.Sprintf("%-9s", l) }
