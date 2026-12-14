package app

import (
	"slices"
	"testing"

	"github.com/VictorArsjad/tardis/internal/keymap"
)

// The keymap shows the e, a and d rows and hints per type; elemTable runs
// them. The two tables must agree, or a key is shown that does nothing or works
// without a row.
func TestEDIT3_TheElementTableAndTheKeymapAgree(t *testing.T) {
	types := keymap.ElemTypes()
	var have []string
	for typ := range elemTable {
		have = append(have, typ)
	}
	slices.Sort(have)
	if !slices.Equal(types, have) {
		t.Fatalf("keymap types %v, elemTable types %v", types, have)
	}
	for _, typ := range types {
		ops := elemTable[typ]
		got := map[keymap.Action]bool{keymap.EditValue: ops.edit != nil, keymap.AddElem: ops.add != nil, keymap.DeleteElem: ops.del != nil}
		for _, a := range []keymap.Action{keymap.EditValue, keymap.AddElem, keymap.DeleteElem} {
			if want := slices.Contains(keymap.ElemActions(typ), a); got[a] != want {
				t.Errorf("%s: action %v has a handler %v, the keymap offers it %v", typ, a, got[a], want)
			}
		}
	}
}
