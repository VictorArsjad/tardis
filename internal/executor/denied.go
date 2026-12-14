package executor

import "strings"

// Denied reports that err is a server reply saying the instance does not serve
// the command: it is unknown (a managed service removed it, or renamed it),
// the user has no ACL permission to run it, or it is disabled (CAP-1). A
// network fault or a timeout is never that, whatever its text says; nor is a
// reply about the data (WRONGTYPE, READONLY, LOADING, a key the ACL forbids).
// It is the one place that decides, next to Classify.
func Denied(err error) bool {
	if err == nil || Classify(err) != FaultNone {
		return false
	}
	return DeniedText(err.Error())
}

// errWords are what follows the ERR prefix when the instance does not serve a
// command, lower case: Redis and Valkey ("unknown command 'X', with args
// beginning with", "unknown subcommand 'x'. Try X HELP."), and the wording
// assumed for managed services that disable a command ("this command is
// disabled", "command not supported"; unverified, see denied_test.go).
var errWords = []string{
	"unknown command", "unknown subcommand", "command is disabled", "command not supported", "command is not supported",
}

// DeniedText is Denied for the text of a reply. It reads the reply's prefix
// token (its first word, as the server wrote it) and nothing else decides:
// only NOPERM and ERR can match, so OOM, MISCONF, NOREPLICAS, EXECABORT,
// NOAUTH, LOADING, BUSY, READONLY, WRONGTYPE, MOVED, ASK, CLUSTERDOWN and
// TRYAGAIN never do, whatever words follow ("OOM command not allowed ..." is a
// moment of low memory, not a missing command).
func DeniedText(s string) bool {
	prefix, rest, _ := strings.Cut(s, " ")
	switch prefix {
	case "NOPERM":
		// NOPERM is also what a key or channel pattern of the ACL answers:
		// that user can run the command, only not on this key.
		return !strings.Contains(strings.ToLower(rest), "to access")
	case "ERR":
		rest = strings.ToLower(rest)
		for _, w := range errWords {
			if strings.Contains(rest, w) {
				return true
			}
		}
	}
	return false
}
