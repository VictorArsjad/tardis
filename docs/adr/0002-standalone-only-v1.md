# v1 connects to standalone Redis only

v1 supports a standalone instance (including managed single-node and primary/replica endpoints) with TLS, ACL users, and database switching. Redis Cluster and Sentinel wait for v2. Cluster changes the core browsing model: SCAN has to run on every primary and the results merged, SELECT doesn't exist, and server stats have to be summed per node. Doing that in v1 would roughly double the work behind the main screen.

## Consequences

The Redis client is go-redis v9, chosen partly because its `UniversalClient` supports Cluster and Sentinel. That keeps v2 an extension, not a rewrite. When tardis connects to a cluster node in v1, it should say so clearly instead of showing a partial keyspace.
