package app_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/app"
)

func keyPress(name string) tea.KeyPressMsg {
	switch name {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "ctrl+u":
		return tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(name)[0], Text: name}
}

// keys feeds named keys to the prompt (no completion hook) and returns the
// prompt and the last result.
func keys(p app.Prompt, names ...string) (app.Prompt, app.PromptResult) {
	var res app.PromptResult
	for _, n := range names {
		p, res = p.Update(keyPress(n), nil)
	}
	return p, res
}

func letters(s string) []string { return strings.Split(s, "") }

// The widget is shared with the `/` filter (ticket 07): another prefix, no
// completion hook, same editing, submit, cancel and history.
func TestRAW2_PromptWorksWithAnotherPrefixAndNoCompletion(t *testing.T) {
	p := app.NewPrompt("/")
	if p.Active() {
		t.Fatal("a new prompt is closed")
	}
	p, _ = keys(p.Open(), append(letters("usr"), "backspace")...)
	p, _ = keys(p, letters("er:*")...)
	if got := p.View(); got != "/user:*█" {
		t.Errorf("view = %q", got)
	}
	if p, _ = keys(p, "tab"); p.Text() != "user:*" {
		t.Errorf("Tab without a hook changed the text: %q", p.Text())
	}
	p, res := keys(p, "enter")
	if res.Event != app.PromptSubmitted || res.Text != "user:*" || p.Active() {
		t.Errorf("Enter: %+v, active %v", res, p.Active())
	}
	p, res = keys(p.Open(), "x", "esc")
	if res.Event != app.PromptCanceled || p.Active() {
		t.Errorf("Esc: %+v, active %v", res, p.Active())
	}
	// History survives the closing and reopening.
	if p, _ = keys(p.Open(), "up"); p.Text() != "user:*" {
		t.Errorf("history: %q", p.Text())
	}
}

// Down past the newest entry brings back what was being typed before the walk.
func TestRAW2_HistoryDownRestoresTheDraft(t *testing.T) {
	p, _ := keys(app.NewPrompt(":").Open(), letters("one")...)
	p, _ = keys(p, "enter")
	p, _ = keys(p.Open(), letters("dra")...)
	p, _ = keys(p, "up")
	if p.Text() != "one" {
		t.Fatalf("up: %q", p.Text())
	}
	if p, _ = keys(p, "down"); p.Text() != "dra" {
		t.Errorf("draft not restored: %q", p.Text())
	}
}

func TestRAW2_CtrlUClearsTheLine(t *testing.T) {
	p, _ := keys(app.NewPrompt(":").Open(), letters("abc")...)
	if p, _ = keys(p, "ctrl+u"); p.Text() != "" || p.View() != ":█" {
		t.Errorf("text %q, view %q", p.Text(), p.View())
	}
}

// The hook is an argument of each Update, so the owner can change what it
// offers over time (the `:db` numbers come from the latest INFO).
func TestRAW2_TabUsesTheHookOfThisCall(t *testing.T) {
	p, _ := keys(app.NewPrompt(":").Open(), "a")
	p, _ = p.Update(keyPress("tab"), func(string) []string { return []string{"alpha", "beta"} })
	if p.Text() != "alpha" {
		t.Errorf("text %q", p.Text())
	}
	p, _ = p.Update(keyPress("tab"), func(string) []string { return nil }) // a run in progress keeps its candidates
	if p.Text() != "beta" {
		t.Errorf("text %q", p.Text())
	}
}

// 07 relies on this: the owner must check Active before routing keys here;
// a closed prompt ignores them.
func TestRAW2_ClosedPromptIgnoresKeys(t *testing.T) {
	p, res := keys(app.NewPrompt(":"), "x", "enter")
	if p.Text() != "" || res.Event != app.PromptNone {
		t.Errorf("text %q, result %+v", p.Text(), res)
	}
}

func TestKEYS4_OpenWithPrefillsTheTextAndKeepsTheHistory(t *testing.T) {
	p := app.NewPrompt("/").Open()
	p, _ = keys(p, "a", "b", "enter")
	p = p.OpenWith("user:*")
	if !p.Active() || p.Text() != "user:*" || p.View() != "/user:*█" {
		t.Fatalf("active=%v text=%q view=%q", p.Active(), p.Text(), p.View())
	}
	p, _ = keys(p, "backspace", "x")
	if p.Text() != "user:x" {
		t.Errorf("text = %q, want the prefill to be editable", p.Text())
	}
	p, _ = keys(p, "ctrl+u", "up")
	if p.Text() != "ab" {
		t.Errorf("up = %q, want the history to survive OpenWith", p.Text())
	}
	p, _ = keys(p, "down")
	if p.Text() != "" { // the draft was the empty line after ctrl-u
		t.Errorf("down = %q", p.Text())
	}
}

func TestRAW2_ForgetDropsTheLineJustSubmitted(t *testing.T) {
	p := app.NewPrompt(":").Open()
	for _, line := range []string{"one", "two"} {
		p = p.Open()
		for _, r := range line {
			p, _ = p.Update(tea.KeyPressMsg{Code: r, Text: string(r)}, nil)
		}
		p, _ = p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, nil)
	}
	p = p.Forget().Open()
	p, _ = p.Update(tea.KeyPressMsg{Code: tea.KeyUp}, nil)
	if p.Text() != "one" {
		t.Errorf("↑ after Forget = %q, want one", p.Text())
	}
	p, _ = p.Update(tea.KeyPressMsg{Code: tea.KeyUp}, nil)
	if p.Text() != "one" {
		t.Errorf("history should hold only one: %q", p.Text())
	}
	if q := app.NewPrompt(":").Forget(); q.Text() != "" { // nothing to forget is not an error
		t.Errorf("%q", q.Text())
	}
}
