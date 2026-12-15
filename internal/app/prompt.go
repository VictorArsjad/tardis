package app

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Prompt is the one-line input on the bottom of the screen: a prefix (":" for
// commands, "/" for the filter), the text typed so far, and a cursor at the
// end. The `:` command prompt uses it here; the `/` filter prompt (ticket 07)
// reuses it with its own prefix and without a completion hook.
//
// It is a value: every method returns the new Prompt. It owns editing, history
// and tab completion, and nothing about what the text means; the owner reads
// the PromptResult that Update returns. The history outlives each opening, so
// up/down walk everything submitted in this session through this prompt.
//
// The owner must check Active before routing a key press here: while the
// prompt is open it takes every key, and while it is closed Update ignores them.
type Prompt struct {
	prefix string
	open   bool
	text   string

	history []string
	hpos    int    // index into history while walking it; len(history) when not
	draft   string // what was typed before the first Up, restored by Down past the end

	cands []string // the candidates of the Tab in progress, nil when none
	cidx  int
}

// PromptEvent is what a key press did to the prompt besides editing it.
type PromptEvent int

const (
	// PromptNone: the text changed or nothing happened; the prompt stays open.
	PromptNone PromptEvent = iota
	// PromptSubmitted: Enter. The prompt is closed; the text is in the second
	// result of Update and is in the history unless it was empty.
	PromptSubmitted
	// PromptCanceled: Esc. The prompt is closed and nothing is kept.
	PromptCanceled
)

// PromptResult is what one key press did besides editing the text. Text is
// the submitted line when Event is PromptSubmitted, and empty otherwise.
type PromptResult struct {
	Event PromptEvent
	Text  string
}

// maxPromptHistory bounds the session history.
const maxPromptHistory = 200

// NewPrompt returns a closed prompt.
func NewPrompt(prefix string) Prompt { return Prompt{prefix: prefix} }

// Open shows the prompt with empty text.
func (p Prompt) Open() Prompt {
	p.open, p.text, p.draft = true, "", ""
	p.hpos = len(p.history)
	p.cands = nil
	return p
}

// OpenWith shows the prompt with text already in it, to edit (the filter
// prompt starts from the current filter). Otherwise it is Open.
func (p Prompt) OpenWith(text string) Prompt {
	p = p.Open()
	p.text = text
	return p
}

// Forget removes the line just submitted from the history, so a line that
// carries a credential cannot be recalled with ↑. Call it right after the
// PromptSubmitted result and before anything else is submitted.
func (p Prompt) Forget() Prompt {
	if n := len(p.history); n > 0 {
		p.history = slices.Clone(p.history[:n-1])
	}
	p.hpos = len(p.history)
	return p
}

// Active reports whether the prompt is open and so owns the key presses.
func (p Prompt) Active() bool { return p.open }

// Text is what has been typed.
func (p Prompt) Text() string { return p.text }

// Update handles one key press. While the prompt is closed it does nothing.
// ctrl-c is not handled: quitting stays with the root model.
//
// complete may be nil. Otherwise Tab asks it for the full replacement texts
// that fit the text typed so far and cycles through them on repeated presses;
// the hook is passed on every call so the owner can offer what is current.
func (p Prompt) Update(k tea.KeyPressMsg, complete func(text string) []string) (Prompt, PromptResult) {
	if !p.open {
		return p, PromptResult{}
	}
	key := k.String()
	if key != "tab" {
		p.cands = nil // any other key ends the Tab in progress
	}
	switch key {
	case "enter":
		text := p.text
		p.open = false
		if strings.TrimSpace(text) != "" && (len(p.history) == 0 || p.history[len(p.history)-1] != text) {
			// A copy, never an append or a reslice of the old slice: earlier
			// copies of the Prompt value keep the history they had.
			keep := p.history
			if len(keep) >= maxPromptHistory {
				keep = keep[len(keep)-maxPromptHistory+1:]
			}
			p.history = append(slices.Clone(keep), text)
		}
		return p, PromptResult{PromptSubmitted, text}
	case "esc":
		p.open, p.text = false, ""
		return p, PromptResult{Event: PromptCanceled}
	case "backspace":
		if r := []rune(p.text); len(r) > 0 {
			p.text = string(r[:len(r)-1])
		}
	case "ctrl+u":
		p.text = ""
	case "up":
		if p.hpos > 0 {
			if p.hpos == len(p.history) {
				p.draft = p.text
			}
			p.hpos--
			p.text = p.history[p.hpos]
		}
	case "down":
		switch {
		case p.hpos < len(p.history)-1:
			p.hpos++
			p.text = p.history[p.hpos]
		case p.hpos == len(p.history)-1:
			p.hpos++
			p.text = p.draft
		}
	case "tab":
		p = p.tab(complete)
	default:
		if k.Text != "" {
			p.text += k.Text
			p.hpos = len(p.history) // typing leaves the history walk
		}
	}
	return p, PromptResult{}
}

// tab puts the next candidate in the text. The candidates are fixed when the
// first Tab of a run is pressed, so cycling is not disturbed by the text the
// previous Tab put in.
func (p Prompt) tab(complete func(string) []string) Prompt {
	if complete == nil {
		return p
	}
	if p.cands == nil {
		p.cands = complete(p.text)
		p.cidx = -1
	}
	if len(p.cands) == 0 {
		return p
	}
	p.cidx = (p.cidx + 1) % len(p.cands)
	p.text = p.cands[p.cidx]
	if len(p.cands) == 1 { // accepted outright: the next Tab completes the new text
		p.cands = nil
	}
	return p
}

// View is the prompt line: prefix, text and a block for the cursor.
func (p Prompt) View() string { return p.prefix + p.text + "█" }
