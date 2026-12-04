package msg

// The full-screen message on a Redis Cluster node (CONN-8): fixed text, so it
// needs no escaping.
const (
	ClusterNode = "This is a Redis Cluster node. Cluster is not supported in v1."
	PressAnyKey = "Press any key to exit."
)
