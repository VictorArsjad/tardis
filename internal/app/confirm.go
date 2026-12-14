package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/flash"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/layout"
	"github.com/VictorArsjad/tardis/internal/msg"
	"github.com/VictorArsjad/tardis/internal/overlay"
)

// The confirm dialog (EDIT-1, ADR-0003) is the one way a write reaches Redis
// from a key: every write builds a confirmContent with the commands it wants
// sent. The dialog shows exactly cmds, and y sends exactly cmds (the same
// slice), so what the user read is what the executor gets. Default is No: Enter
// and Esc cancel. Tickets 16, 17 and 19 reuse it with their own commands.

// writeDone runs once every command of a confirmed write was accepted by
// Redis, with their results: it refreshes what the write changed (EDIT-11) or,
// for a RENAMENX that found the name taken, asks the next question.
type writeDone func(Model, []executor.Result) (Model, tea.Cmd)

// replyGrace is how long a dialog that a reply opened ignores y. The user may
// have pressed y twice, or typed it for something else, in the time Redis took
// to answer: a dialog that appears on its own must not be confirmable by that.
const replyGrace = 300 * time.Millisecond

// confirmContent is the confirm dialog overlay.
//
// How the commands are sent: by default one after another, stopping at the
// first error. Use that when a later command must not run after an earlier
// one failed, even if the earlier one's effect then stays (ticket 17's list
// delete: LSET the tombstone, then LREM it; if LSET fails, LREM must not run).
// With atomic they go between MULTI and EXEC (Executor.Tx): no other client's
// command runs in between, but a command that fails inside EXEC does not undo
// the others. Use that when the commands are one change that nobody should see
// half-done (a set member edit: SREM the old member and SADD the new one).
type confirmContent struct {
	cmds   []executor.Cmd
	note   string // a warning shown above the commands, empty for none
	atomic bool   // send in MULTI/EXEC instead of one by one
	done   writeDone
	// partial runs when some commands went through and a later one failed, so
	// the screen shows what the first ones changed (EDIT-11). Nil: only the
	// header refreshes. The error is flashed either way.
	partial writeDone
	// verify, when set, runs just before the first command is sent, and a
	// message it returns stops the write: nothing is sent. It is the last
	// look at something the dialog assumed (the list item at an index, a new
	// key's name being free). It is best effort: Redis can change between
	// verify and the commands, which are not atomic with it.
	verify func(executor.Executor) error
	// back is the overlay n returns to (the editor, with its text), nil to just close.
	back overlayContent
	// abbrevArg, when not 0, is the index of the argument (of each command)
	// that the dialog shows cut when it is long: the value of an edit write,
	// which can be 64 KB. It is display only: the slice sent is cmds, whole.
	// Argument 0 is the command name, so 0 means none.
	abbrevArg int
	// notBefore is the time before which y is ignored; zero for a dialog the
	// user asked for with a key (see replyGrace).
	notBefore time.Time
	// raw marks the write of a raw command (RAW-6): its reply, or its error,
	// goes to the raw pane, not to a flash. typed is the command as the user
	// typed it when tardis sends a rewritten one (DEL as UNLINK), else nil.
	raw   bool
	typed []string
}

// confirmFromReply opens c as the answer to a reply (the RENAME overwrite
// after RENAMENX said 0). It never takes the screen from the user: when an
// overlay or a prompt is open, busy is flashed instead. The dialog ignores y
// for replyGrace.
func (m Model) confirmFromReply(c confirmContent, busy flash.Message) (Model, tea.Cmd) {
	if m.over != nil || m.cmd.Active() || m.flt.Active() || m.ask.Active() {
		return m.Show(busy)
	}
	c.notBefore = m.opts.Clock.Now().Add(replyGrace)
	return m.showOverlay(c), nil
}

// cmdText is a command as the dialog shows it: arguments escaped to be safe to
// draw, as the log and the command bar show them.
func cmdText(c executor.Cmd) string {
	parts := make([]string, len(c.Args))
	for i, a := range c.Args {
		parts[i] = dialogArg(fmt.Sprint(a))
	}
	return strings.Join(parts, " ")
}

// dialogArg is one argument as only the dialog shows it, where the reader
// decides whether to send it: a backslash is doubled, so the text `\xff` and
// the raw byte 0xff (shown `\xff` by EscapeName) differ, and an argument that
// is empty or has a space is double-quoted, so where it ends is clear. The
// keys list and the log keep EscapeName alone.
func dialogArg(a string) string {
	e := layout.EscapeName(strings.ReplaceAll(a, `\`, `\\`))
	if a == "" || strings.Contains(a, " ") {
		return `"` + strings.ReplaceAll(e, `"`, `\"`) + `"`
	}
	return e
}

// maxDialogArg is how many runes of the value argument an abbreviating dialog shows.
const maxDialogArg = 200

// cmdTextShort is cmdText with argument at, the value, cut to maxDialogArg
// runes and followed by its real size in bytes when it is longer.
// This is the one place the dialog does not show the whole command: a text a
// person typed into the editor can be 64 KB, and a dialog of that size cannot
// be read. The keys, fields and every other argument are always whole, and the
// command that is sent is never shortened.
func cmdTextShort(c executor.Cmd, at int) string {
	parts := make([]string, len(c.Args))
	for i, a := range c.Args {
		s := fmt.Sprint(a)
		if r := []rune(s); i == at && len(r) > maxDialogArg {
			parts[i] = dialogArg(string(r[:maxDialogArg])) + msg.Abbrev(len(s))
			continue
		}
		parts[i] = dialogArg(s)
	}
	return strings.Join(parts, " ")
}

const confirmIndent = "  "

// redactedCmd is c with its credential arguments masked, for display only.
func redactedCmd(c executor.Cmd) executor.Cmd {
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		args[i] = fmt.Sprint(a)
	}
	return executor.Cmd{Args: toAny(executor.RedactArgs(args))}
}

// Rebuild is the dialog: the warning, if any, then each command, the last one
// followed by the question. Long lines wrap so that no part of a command is cut.
func (c confirmContent) Rebuild(m Model) overlay.Box {
	wrapW := max(10, m.w-12)
	var lines []string
	add := func(text string) {
		for _, l := range strings.Split(ansi.Hardwrap(text, wrapW, true), "\n") {
			lines = append(lines, confirmIndent+l)
		}
	}
	lines = append(lines, "")
	if c.note != "" {
		add(c.note)
		lines = append(lines, "")
	}
	for i, cmd := range c.cmds {
		if c.raw { // what the user typed may carry a credential: show it masked, send it whole
			cmd = redactedCmd(cmd)
		}
		text := cmdText(cmd)
		if c.abbrevArg > 0 {
			text = cmdTextShort(cmd, c.abbrevArg)
		}
		if i == len(c.cmds)-1 {
			text += " " + msg.ConfirmQuestion
		}
		add(text)
	}
	lines = append(lines, "")
	return overlay.New(msg.ConfirmTitle, keymap.FooterLine(keymap.Confirm, c.ctx(m)), lines)
}

// ctx is the keymap context of the dialog: the way back to the editor changes
// the footer.
func (c confirmContent) ctx(m Model) keymap.Ctx {
	k := m.keyCtx()
	k.BackToEditor = c.back != nil
	return k
}

// Key: y sends the commands; n, Enter and Esc cancel; every other key does
// nothing. y is ignored until notBefore, and while a write is in flight.
func (c confirmContent) Key(m Model, k tea.KeyPressMsg) (Model, tea.Cmd) {
	switch a, _ := keymap.Match(keymap.Confirm, c.ctx(m), k.String()); a {
	case keymap.ConfirmYes:
		if m.writing || m.opts.Clock.Now().Before(c.notBefore) {
			return m, nil
		}
		m.writing = true
		return m.closeOverlay(), c.send(m.exec, m.db)
	case keymap.ConfirmNo:
		if c.back != nil {
			return m.closeOverlay().showOverlay(c.back), nil
		}
		return m.closeOverlay(), nil
	}
	return m, nil
}

// wroteMsg is the outcome of a confirmed write: the results of the commands
// that were sent, in order, and the database they were sent in. Sequentially
// sent commands stop at an error, so the last result is the error when there
// is one (a LSET that fails must not be followed by its LREM); a transaction
// has a result for every command.
type wroteMsg struct {
	done    writeDone
	partial writeDone
	results []executor.Result
	db      int
	refused error    // verify stopped the write: nothing was sent
	raw     bool     // the reply of a raw command: see confirmContent.raw
	typed   []string // raw: the command as typed, when it was rewritten
}

func (c confirmContent) send(exec executor.Executor, db int) tea.Cmd {
	cmds := slices.Clone(c.cmds)
	if c.raw { // a raw write is the user's typed command, never a capability denial
		for i := range cmds {
			cmds[i].Raw = true
		}
	}
	return func() tea.Msg {
		if c.verify != nil {
			if err := c.verify(exec); err != nil {
				return wroteMsg{refused: err, db: db}
			}
		}
		var rs []executor.Result
		if c.atomic {
			rs = exec.Tx(context.Background(), cmds)
		} else {
			for _, cmd := range cmds {
				r := exec.Do(context.Background(), cmd)
				rs = append(rs, r)
				if r.Err != nil {
					break
				}
			}
		}
		return wroteMsg{done: c.done, partial: c.partial, results: rs, db: db, raw: c.raw, typed: c.typed}
	}
}

// wrote handles the outcome of a write. An error is flashed; if some command
// went through before it, the screen is refreshed too (partial), as the key
// changed. A reply from before a `:db` is dropped, as the header's is.
func (m Model) wrote(w wroteMsg) (Model, tea.Cmd) {
	m.writing = false
	if w.db != m.db {
		return m, nil
	}
	if w.refused != nil {
		switch {
		case errors.Is(w.refused, errItemChanged):
			return m.Show(msg.ItemChanged())
		case errors.Is(w.refused, errMemberGone):
			return m.Show(msg.MemberGone())
		case errors.Is(w.refused, errKeyTaken):
			return m.Show(msg.KeyExists())
		}
		return m.showFailure(w.refused, msg.ReadFailed)
	}
	if w.raw {
		return m.rawWrote(w)
	}
	failed := slices.IndexFunc(w.results, func(r executor.Result) bool { return r.Err != nil })
	if failed < 0 {
		return w.done(m, w.results)
	}
	var fl tea.Cmd
	if res := w.results[failed]; executor.Classify(res.Err) != executor.FaultNone {
		// Not suppressed: after a timeout or a dropped connection nobody knows
		// whether Redis ran the write.
		m, fl = m.Show(msg.WriteUncertain(res.Record.Display(), executor.Classify(res.Err)))
	} else if !m.covered(res.Record) { // a refused command is flashed once, by the capability registry (CAP-2)
		m, fl = m.Show(msg.WriteFailed(res.Err))
	}
	if !slices.ContainsFunc(w.results, func(r executor.Result) bool { return r.Err == nil }) {
		return m, fl
	}
	if w.partial == nil {
		return m, tea.Batch(fl, m.refresh())
	}
	m, c := w.partial(m, w.results)
	return m, tea.Batch(fl, c)
}
