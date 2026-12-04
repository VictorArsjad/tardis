package msg_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/msg"
)

// CONN-8: the full-screen message uses the PRD's wording, verbatim.
func TestCONN8_ClusterScreenTexts(t *testing.T) {
	if msg.ClusterNode != "This is a Redis Cluster node. Cluster is not supported in v1." {
		t.Errorf("ClusterNode = %q", msg.ClusterNode)
	}
	if msg.PressAnyKey != "Press any key to exit." {
		t.Errorf("PressAnyKey = %q", msg.PressAnyKey)
	}
}
