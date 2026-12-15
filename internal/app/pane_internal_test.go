package app

import (
	"context"
	"testing"

	"github.com/VictorArsjad/tardis/internal/executor"
	"github.com/VictorArsjad/tardis/internal/keymap"
	"github.com/VictorArsjad/tardis/internal/value"
)

// stubWindow is a Window of neither kind.
type stubWindow struct{}

func (stubWindow) Title() string        { return "" }
func (stubWindow) Empty() bool          { return false }
func (stubWindow) Detect() value.Format { return value.Text }
func (stubWindow) More() bool           { return false }
func (stubWindow) Next(context.Context, executor.Executor, string) (value.Window, error) {
	return nil, value.ErrEnd
}

// stubTable is a Table of n rows of one cell.
type stubTable struct {
	stubWindow
	n int
}

func (stubTable) Header() []string { return []string{"A"} }
func (t stubTable) Cells(value.Format, bool) ([][]string, value.Note) {
	rows := make([][]string, t.n)
	for i := range rows {
		rows[i] = []string{"x"}
	}
	return rows, value.NoteNone
}
func (stubTable) Element(int, int) ([]byte, bool) { return nil, true }
func (stubTable) Offset() int                     { return 0 }
func (stubTable) Index(int, []byte) (int, bool)   { return 0, false }
func (stubTable) Caveat() value.Caveat            { return value.Caveat{} }

func TestVIEW5_ATablePaneSaysWhichRowIsSelected(t *testing.T) {
	lay := screenLayout{valueW: 40, bodyH: 10}
	p := newPane(stubTable{n: 5}, value.Text, false, 40)
	if row, ok := p.selected(); row != 0 || !ok {
		t.Errorf("at the open: %d %v", row, ok)
	}
	p = p.scroll(keymap.ScrollDown, lay).scroll(keymap.ScrollDown, lay)
	if row, _ := p.selected(); row != 2 {
		t.Errorf("after j j: %d", row)
	}
	p = p.scroll(keymap.ScrollBottom, lay)
	if row, _ := p.selected(); row != 4 {
		t.Errorf("after G: %d", row)
	}
	if _, ok := newPane(stubTable{}, value.Text, false, 40).selected(); ok {
		t.Error("an empty table selects nothing")
	}
}

func TestNewPanePanicsOnAWindowOfNeitherKind(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	newPane(stubWindow{}, value.Text, false, 40)
}
