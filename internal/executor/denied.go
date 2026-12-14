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

// deniedWords are the texts, lower case, of the replies that mean a command is
// not served: Redis and Valkey (unknown command, unknown subcommand, NOPERM),
// and the managed services that disable commands (ElastiCache, MemoryDB, Azure
// Cache, Memorystore: "unknown command", "this command is disabled",
// "command not allowed", "command not supported").
var deniedWords = []string{
	"unknown command", "unknown subcommand", "command is disabled", "command is not allowed",
	"command not allowed", "command not supported", "command is not supported", "command is not available",
}

// DeniedText is Denied for the text of a reply.
func DeniedText(s string) bool {
	s = strings.ToLower(s)
	for _, w := range deniedWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	// NOPERM is also what a key or channel pattern of the ACL answers: that
	// user can run the command, only not on this key.
	return strings.HasPrefix(s, "noperm") && !strings.Contains(s, "to access")
}
