package app

import "testing"

func TestAC19_ScreenLayoutIsOneValuePerRender(t *testing.T) {
	for _, tc := range []struct {
		name           string
		w, frameH      int
		deep, bordered bool
		want           screenLayout
	}{
		{"narrow list", 80, 20, false, true, screenLayout{mode: modeSingle, focus: focusKeys, keysW: 78, valueW: 78, bodyH: 18, bordered: true}},
		{"narrow value", 80, 20, true, true, screenLayout{mode: modeSingle, focus: focusValue, keysW: 78, valueW: 78, bodyH: 18, bordered: true}},
		{"99 is narrow", 99, 20, false, true, screenLayout{mode: modeSingle, focus: focusKeys, keysW: 97, valueW: 97, bodyH: 18, bordered: true}},
		{"100 splits", 100, 20, false, true, screenLayout{mode: modeSplit, focus: focusKeys, keysW: 46, valueW: 51, bodyH: 18, bordered: true}},
		{"101 splits", 101, 20, false, true, screenLayout{mode: modeSplit, focus: focusKeys, keysW: 46, valueW: 52, bodyH: 18, bordered: true}},
		{"wide value focus", 120, 30, true, true, screenLayout{mode: modeSplit, focus: focusValue, keysW: 46, valueW: 71, bodyH: 28, bordered: true}},
		{"unbordered", 80, 20, false, false, screenLayout{mode: modeSingle, focus: focusKeys, keysW: 80, valueW: 80, bodyH: 20, bordered: false}},
		{"unbordered split", 120, 20, false, false, screenLayout{mode: modeSplit, focus: focusKeys, keysW: 47, valueW: 72, bodyH: 20, bordered: false}},
	} {
		if got := newLayout(tc.w, tc.frameH, tc.deep, tc.bordered); got != tc.want {
			t.Errorf("%s: newLayout = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
