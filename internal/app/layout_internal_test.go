package app

import "testing"

func TestAC19_ScreenLayoutIsOneValuePerRender(t *testing.T) {
	for _, tc := range []struct {
		name          string
		w, frameH     int
		deep, minimal bool
		want          screenLayout
	}{
		{"narrow list", 80, 20, false, false, screenLayout{mode: modeSingle, focus: focusKeys, keysW: 78, valueW: 78, bodyH: 18}},
		{"narrow value", 80, 20, true, false, screenLayout{mode: modeSingle, focus: focusValue, keysW: 78, valueW: 78, bodyH: 18}},
		{"99 is narrow", 99, 20, false, false, screenLayout{mode: modeSingle, focus: focusKeys, keysW: 97, valueW: 97, bodyH: 18}},
		{"100 splits", 100, 20, false, false, screenLayout{mode: modeSplit, focus: focusKeys, keysW: 46, valueW: 51, bodyH: 18}},
		{"101 splits", 101, 20, false, false, screenLayout{mode: modeSplit, focus: focusKeys, keysW: 46, valueW: 52, bodyH: 18}},
		{"wide value focus", 120, 30, true, false, screenLayout{mode: modeSplit, focus: focusValue, keysW: 46, valueW: 71, bodyH: 28}},
		{"minimal narrow", 80, 20, false, true, screenLayout{mode: modeSingle, focus: focusKeys, minimal: true, keysW: 80, valueW: 80, bodyH: 20}},
		// Minimal mode is single-pane even at split width (ticket 24).
		{"minimal is single at 120", 120, 20, false, true, screenLayout{mode: modeSingle, focus: focusKeys, minimal: true, keysW: 120, valueW: 120, bodyH: 20}},
		// B1: the minimal value title row comes out of bodyH when deep.
		{"minimal value at 120", 120, 20, true, true, screenLayout{mode: modeSingle, focus: focusValue, minimal: true, keysW: 120, valueW: 120, bodyH: 19}},
		{"minimal value narrow", 80, 20, true, true, screenLayout{mode: modeSingle, focus: focusValue, minimal: true, keysW: 80, valueW: 80, bodyH: 19}},
	} {
		if got := newLayout(tc.w, tc.frameH, tc.deep, tc.minimal); got != tc.want {
			t.Errorf("%s: newLayout = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
