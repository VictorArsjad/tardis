package header

import (
	"fmt"
	"strings"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
)

// State is what the header knows: the last good values and whether the last
// refresh failed (HEAD-3).
type State struct {
	Info  Info
	Keys  int
	known bool // Keys came from a real DBSIZE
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
	n, isInt := dbsize.Value.(int64)
	if !isInt {
		if i, ok := dbsize.Value.(int); ok {
			n = int64(i)
		}
	}
	return State{Info: ParseInfo(text), Keys: int(n), known: true}, nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// View draws the header line for a terminal width: the instance on the left
// and the current flash, if any, at the right end (HELP-5).
func (s State) View(addr string, db int, f *flash.Message, width int) string {
	keys := "-"
	if s.known {
		keys = fmt.Sprint(s.Keys)
	}
	server := dash(strings.TrimSpace(s.Info.Server + " " + s.Info.Version))
	left := fmt.Sprintf(" %s  db%d  %s  %s  keys %s  mem %s  clients %s",
		addr, db, server, dash(s.Info.Role), keys, dash(s.Info.Memory), dash(s.Info.Clients))
	if s.Stale {
		left += " (stale)"
	}
	right := ""
	if f != nil {
		right = f.Text + " "
		if room := width - len([]rune(left)) - 2; len([]rune(right)) > room {
			if room < 2 {
				right = ""
			} else {
				right = string([]rune(right)[:room-2]) + "… "
			}
		}
	}
	pad := width - len([]rune(left)) - len([]rune(right))
	if pad < 0 {
		return string([]rune(left)[:width])
	}
	return left + strings.Repeat(" ", pad) + right
}
