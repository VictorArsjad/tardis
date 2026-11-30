// Package header holds the header strip: INFO parsing, the refresh state
// (last values, stale mark) and the one-line view (HEAD-1..3).
package header

import "strings"

// Info is what the header shows from INFO. An empty field was missing from
// the reply and is drawn as "-".
type Info struct {
	Server  string // "Redis" or "Valkey"
	Version string
	Role    string // "master" or "replica"
	Memory  string // used_memory_human
	Clients string // connected_clients
}

// ParseInfo reads the text of an INFO reply. It never fails: unknown or
// missing fields are left empty.
func ParseInfo(text string) Info {
	f := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, "#") {
			f[k] = v
		}
	}
	var in Info
	switch {
	case f["valkey_version"] != "":
		in.Server, in.Version = "Valkey", f["valkey_version"]
	case f["redis_version"] != "":
		in.Server, in.Version = "Redis", f["redis_version"]
		if f["server_name"] == "valkey" {
			in.Server = "Valkey"
		}
	}
	switch f["role"] {
	case "slave":
		in.Role = "replica"
	default:
		in.Role = f["role"]
	}
	in.Memory = f["used_memory_human"]
	in.Clients = f["connected_clients"]
	return in
}
