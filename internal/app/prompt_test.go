package app_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
)

func typeInto(p app.Prompt, s string) app.Prompt {
	for _, r := range s {
		p, _, _ = p.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return p
}

// The widget is shared with the `/` filter (ticket 07): another prefix, no
// completion hook, same editing, submit, cancel and history.
func TestRAW2_PromptWorksWithAnotherPrefixAndNoCompletion(t *testing.T) {
	p := app.NewPrompt("/", nil)
	if p.Active() {
		t.Fatal("a new prompt is closed")
	}
	p = typeInto(p.Open(), "usr")
	p, _, _ = p.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	p = typeInto(p, "er:*")
	if got := p.View(); got != "/user:*█" {
		t.Errorf("view = %q", got)
	}
	if p, _, _ = p.Update(tea.KeyPressMsg{Code: tea.KeyTab}); p.Text() != "user:*" {
		t.Errorf("Tab without a hook changed the text: %q", p.Text())
	}
	p, ev, text := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if ev != app.PromptSubmitted || text != "user:*" || p.Active() {
		t.Errorf("Enter: event %v, text %q, active %v", ev, text, p.Active())
	}
	p, _, _ = typeInto(p.Open(), "x"), 0, 0
	p, ev, _ = p.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if ev != app.PromptCanceled || p.Active() {
		t.Errorf("Esc: event %v, active %v", ev, p.Active())
	}
	// History survives the closing and reopening.
	p, _, _ = p.Open().Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if p.Text() != "user:*" {
		t.Errorf("history: %q", p.Text())
	}
}
