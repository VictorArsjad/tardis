package app

import "testing"

// MIN-7: the mode decision table. An explicit choice (from --minimal or z)
// wins over the height; with no choice, fewer than 24 rows is minimal.
func TestMIN7_ModeDecisionTable(t *testing.T) {
	for _, tc := range []struct {
		choice layoutChoice
		h      int
		want   bool
	}{
		{choiceUnset, 12, true},
		{choiceUnset, 23, true},
		{choiceUnset, 24, false},
		{choiceUnset, 40, false},
		{choiceMinimal, 12, true},
		{choiceMinimal, 24, true},
		{choiceMinimal, 40, true},
		{choiceFull, 12, false},
		{choiceFull, 23, false},
		{choiceFull, 24, false},
		{choiceFull, 40, false},
	} {
		m := Model{modeChoice: tc.choice, h: tc.h}
		if got := m.minimal(); got != tc.want {
			t.Errorf("choice %v at %d rows: minimal = %v, want %v", tc.choice, tc.h, got, tc.want)
		}
	}
}

// MIN-1..4: minimal mode is single-pane at any width (no split) and
// unbordered (bordered is derived as !minimal; there is no field for it).
func TestMIN1_MinimalLayoutIsSinglePaneAndUnbordered(t *testing.T) {
	lay := newLayout(120, 20, false, true)
	if !lay.minimal || lay.mode != modeSingle || lay.keysW != 120 || lay.valueW != 120 || lay.bodyH != 20 {
		t.Errorf("minimal layout = %+v, want single pane full width, bodyH 20", lay)
	}
	lay = newLayout(120, 20, true, true)
	if lay.focus != focusValue || lay.valueW != 120 || lay.bodyH != 19 {
		t.Errorf("minimal value layout = %+v, want the value pane full width with the title row out of bodyH (19)", lay)
	}
	lay = newLayout(120, 20, false, false)
	if lay.minimal || lay.mode != modeSplit {
		t.Errorf("full layout = %+v, want split (bordered by derivation)", lay)
	}
}
