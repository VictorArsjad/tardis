package value_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/keys"
	"github.com/VictorArsjad/tardis/internal/testkit"
)

// Every type the keys list says it can open has a reader: Open gives it a window.
func TestVIEW1_EverySupportedTypeOpensToAWindow(t *testing.T) {
	ks := &testkit.Keyspace{
		Names:   []string{"string", "hash", "set", "list", "zset", "stream"},
		Values:  map[string]string{"string": "v"},
		Hashes:  map[string][]testkit.Field{"hash": {{Name: "f", Value: "v"}}},
		Sets:    map[string][]string{"set": {"m"}},
		Lists:   map[string][]string{"list": {"i"}},
		ZSets:   map[string][]testkit.ZMember{"zset": {{Member: "m", Score: "1"}}},
		Streams: map[string][]testkit.StreamEntry{"stream": {{ID: "1-0", Fields: []testkit.Field{{Name: "a", Value: "b"}}}}},
	}
	seen := 0
	for _, typ := range []string{"string", "hash", "set", "list", "zset", "stream", "none", "ReJSON-RL", "module"} {
		if !keys.Supported(typ) {
			continue
		}
		seen++
		f, ctx := setup(t, ks)
		if o := open(t, ctx, f, typ); o.Window == nil || o.Info.Type != typ {
			t.Errorf("supported type %s opened to %+v", typ, o)
		}
	}
	if seen != 6 {
		t.Errorf("%d of the six readable types are supported", seen)
	}
}
