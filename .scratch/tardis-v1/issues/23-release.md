# 23: Release

**What to build:** tardis ships: binaries for linux/darwin on amd64/arm64, a distroless container image for `kubectl debug --image`, and a README that gets a user connected from inside a pod.

**Blocked by:** 20 (Read-only mode), 21 (Capability degradation), 22 (Terminal resilience)

**Status:** ready-for-agent

- [ ] goreleaser builds `tar.gz` plus checksums for linux/darwin amd64/arm64 (A2).
- [ ] A multi-arch image based on `gcr.io/distroless/static` (A3, A8).
- [ ] README: install, connect flags, read-only mode, `kubectl port-forward` and `ssh -L` recipes, the shortcut table.
- [ ] Latency benchmarks for NFR-13 and NFR-14 run and report in CI.
- [ ] AC-21 measured on linux/amd64 and darwin/arm64 and recorded in Comments.
- [ ] Manual check: start inside `kubectl exec` with `TERM` unset (A4).
- [ ] `make check` passes.
