package app_test

import (
	"context"
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/VictorArsjad/tardis/internal/executor"
)

// BenchmarkCMD4_LogKeypressWithAFullRing is what one key press costs while the
// log is open over a full 5,000-record ring: Update, then the View Bubble Tea
// draws after it.
func BenchmarkCMD4_LogKeypressWithAFullRing(b *testing.B) {
	t := &testing.T{}
	m, f := startLog(t, 120, 40)
	f.Script("GET", executor.Reply{Value: "v"}, 0)
	for i := 0; i < executor.HistoryCap; i++ {
		f.Do(context.Background(), executor.Cmd{Args: []any{"GET", fmt.Sprintf("key:%05d", i)}})
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'L', Text: "L"})
	keys := []tea.KeyPressMsg{{Code: 'k', Text: "k"}, {Code: 'j', Text: "j"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m, _ = m.Update(keys[i%2])
		_ = m.View()
	}
}
