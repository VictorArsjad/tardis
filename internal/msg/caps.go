package msg

import (
	"fmt"
	"strings"

	"github.com/VictorArsjad/tardis/internal/flash"
)

// effects say what a feature's loss changes on screen, the end of its flash
// (CAP-2). A feature that is not here (the COMMAND subcommands, SCAN) has no
// flash: Tab and write detection fall back to the built-in tables silently,
// and a refused SCAN is the error screen (ScanRefused).
var effects = map[string]string{
	"info":     "header fields show -",
	"dbsize":   "key count shows -",
	"type":     "key types show ?",
	"ttl":      "TTLs show ?",
	"exists":   "exact-name pin off",
	"size":     "sizes show ?",
	"unlink":   "d hidden",
	"expire":   "t hidden",
	"persist":  "p and t hidden",
	"renamenx": "r hidden",
	"rename":   "renaming over a taken name off",
	"set":      "string edit and add hidden",
	"hset":     "hash edit and add hidden",
	"hdel":     "hash delete hidden",
	"lset":     "list edit and delete hidden",
	"lrem":     "list delete hidden",
	"rpush":    "list add hidden",
	"sadd":     "set add and edit hidden",
	"srem":     "set delete and edit hidden",
	"zadd":     "sorted set add and edit hidden",
	"zrem":     "sorted set delete hidden",
}

// Quiet reports that losing the feature is not flashed: its fallback is
// invisible (a shorter Tab list) or it has a screen of its own (SCAN).
func Quiet(feature string) bool {
	_, say := effects[feature]
	return !say
}

// Unavailable is the one flash a feature gets when the server refuses its
// command (CAP-2): a missing right is worded as such, any other refusal says
// the instance does not have the command. cmd is the command that was refused,
// reason the server's shortened error text.
func Unavailable(feature, cmd, reason string) flash.Message {
	effect := effects[feature]
	if strings.HasPrefix(strings.ToUpper(reason), "NOPERM") {
		return warn(fmt.Sprintf("NOPERM: %s not allowed for this user; %s", cmd, effect))
	}
	return warn(fmt.Sprintf("%s not available on this instance; %s", cmd, effect))
}

// KeyUnavailable is what a shortcut says when it is pressed while its command
// is refused (CAP-4): the row is gone from the hint bar, the key still answers.
func KeyUnavailable(key, cmd, reason string) flash.Message {
	return warn(fmt.Sprintf("%s: %s unavailable here: %s", key, cmd, reason))
}

// ScanRefused is the full-screen message when SCAN is refused (CAP-5): the
// reason follows on its own line, then PressAnyKey.
const ScanRefused = "SCAN is not available on this instance, so tardis cannot list keys."

// ScanRefusedError is the one line main prints after the screen is left.
func ScanRefusedError(reason string) string {
	return "SCAN is not available on this instance (" + reason + ")"
}
