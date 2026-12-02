package app

import (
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
// the PromptEvent that Update returns. The history outlives each opening, so
// up/down walk everything submitted in this session through this prompt.
type Prompt struct {
	prefix   string
	complete func(text string) []string // optional: candidates for the text typed so far
	open     bool
	text     string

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

// maxPromptHistory bounds the session history.
const maxPromptHistory = 200

// NewPrompt returns a closed prompt. complete may be nil; otherwise Tab asks it
// for the full replacement texts that fit the text typed so far and cycles
// through them on repeated presses.
func NewPrompt(prefix string, complete func(text string) []string) Prompt {
	return Prompt{prefix: prefix, complete: complete}
}

// Open shows the prompt with empty text.
func (p Prompt) Open() Prompt {
	p.open, p.text, p.draft = true, "", ""
	p.hpos = len(p.history)
	p.cands = nil
	return p
}

// Active reports whether the prompt is open and so owns the key presses.
func (p Prompt) Active() bool { return p.open }

// Text is what has been typed.
func (p Prompt) Text() string { return p.text }

// Update handles one key press. While the prompt is closed it does nothing.
// ctrl-c is not handled: quitting stays with the root model.
func (p Prompt) Update(k tea.KeyPressMsg) (Prompt, PromptEvent, string) {
	if !p.open {
		return p, PromptNone, ""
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
			p.history = append(p.history, text)
			if len(p.history) > maxPromptHistory {
				p.history = p.history[1:]
			}
		}
		return p, PromptSubmitted, text
	case "esc":
		p.open, p.text = false, ""
		return p, PromptCanceled, ""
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
		p = p.tab()
	default:
		if k.Text != "" {
			p.text += k.Text
			p.hpos = len(p.history) // typing leaves the history walk
		}
	}
	return p, PromptNone, ""
}

// tab puts the next candidate in the text. The candidates are fixed when the
// first Tab of a run is pressed, so cycling is not disturbed by the text the
// previous Tab put in.
func (p Prompt) tab() Prompt {
	if p.complete == nil {
		return p
	}
	if p.cands == nil {
		p.cands = p.complete(p.text)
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
