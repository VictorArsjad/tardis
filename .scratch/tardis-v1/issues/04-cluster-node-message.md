# 04: Cluster node message

**What to build:** Connecting to a Redis Cluster node shows a full-screen message, "This is a Redis Cluster node. Cluster is not supported in v1.", instead of a partial keyspace. Any key exits.

**Blocked by:** 02 (Regression gate: make check and CI), 03 (Connection config)

**Status:** resolved

- [x] Detected from `cluster_enabled:1` in `INFO cluster`, or from a `MOVED` reply (CONN-8, ADR-0002). A refused `SELECT n` in cluster mode counts too.
- [x] No keyspace is loaded or shown.
- [x] Any key exits with a non-zero code (1, the connection-failure code).
- [x] Integration test against the cluster-mode node (AC-3).
- [x] `make check` passes.
