package msg_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/msg"
)

func TestRAW5_GuardTextsAreStable(t *testing.T) {
	for got, want := range map[string]string{
		msg.RawKeysHint("user:*"):                      "Try: SCAN 0 MATCH user:* COUNT 200, or press / in the keys list",
		msg.RawAdmin:                                   "not available in tardis v1",
		msg.RawReadOnly:                                "read-only mode: this command would change data",
		msg.RawReadOnlyFor("SET"):                      "read-only mode: SET would change data",
		msg.RawBlocking:                                "not available in tardis v1: a blocking command would freeze the screen",
		msg.RawConnState:                               "not available in tardis v1: it changes the state of the connection tardis shares",
		msg.RawScript:                                  "not available in tardis v1: server-side scripts and functions are not run from tardis",
		msg.FlushWarning("FLUSHDB", "db3"):             "FLUSHDB deletes every key in db3.",
		msg.FlushWarning("flushall", "x"):              "FLUSHALL deletes every key in every database.",
		msg.TypeBackAsk("db0"):                         "Type db0 to confirm: ",
		msg.TypeBackSends("FLUSHDB ASYNC"):             "Sends: FLUSHDB ASYNC",
		msg.TooBig("user:1042", "", 5000000, "fields"): "user:1042 has 5,000,000 fields.",
		msg.TooBig("k", "", 70000, "bytes"):            "k is 70,000 bytes.",
		msg.TooBig("h", "f", 1234, "bytes"):            "field f of h is 1,234 bytes.",
		msg.Thousands(999) + msg.Thousands(1000):       "9991,000",
		msg.Thousands(-1234567):                        "-1,234,567",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
