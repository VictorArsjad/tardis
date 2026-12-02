package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// filterKey sends a key press to the open `/` prompt. Enter applies the text
// as the filter (an empty text clears it); Esc closes the prompt and leaves
// the filter as it was.
func (m Model) filterKey(k tea.KeyPressMsg) (Model, tea.Cmd) {
	var res PromptResult
	m.flt, res = m.flt.Update(k, nil)
	if res.Event != PromptSubmitted {
		return m, nil
	}
	if strings.TrimSpace(res.Text) == "" && m.keys.Filter() == "" {
		return m, nil
	}
	var cmd tea.Cmd
	m.keys, cmd = m.keys.SetFilter(res.Text)
	return m, cmd
}
