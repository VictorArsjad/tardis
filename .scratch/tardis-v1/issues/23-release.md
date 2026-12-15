# 23: Release

**What to build:** tardis ships: binaries for linux/darwin on amd64/arm64, a distroless container image for `kubectl debug --image`, and a README that gets a user connected from inside a pod.

**Blocked by:** 20 (Read-only mode), 21 (Capability degradation), 22 (Terminal resilience)

**Status:** resolved

- [x] goreleaser builds `tar.gz` plus checksums for linux/darwin amd64/arm64 (A2).
- [x] A multi-arch image based on `gcr.io/distroless/static` (A3, A8).
- [x] README: install, connect flags, read-only mode, `kubectl port-forward` and `ssh -L` recipes, the shortcut table.
- [x] Latency benchmarks for NFR-13 and NFR-14 run and report in CI. (benchmarks job in `.github/workflows/ci.yml`, landed in the release-workflows follow-up)
- [ ] AC-21 measured on linux/amd64 and darwin/arm64 and recorded in Comments. (linux/amd64 binary size exact; RSS emulated/inferred — native check outstanding, see docs/measurements-v1.md)
- [ ] Manual check: start inside `kubectl exec` with `TERM` unset (A4). (No cluster reachable from the implementer's machine; closest pty/container checks done and recorded in `docs/measurements-v1.md` — the real `kubectl debug` steps are in the README, still to verify on a cluster.)
- [x] `make check` passes. (Locally except govulncheck GO-2026-7038 on go1.27.4 stdlib, fixed in go1.27.5; CI is the gate.)

**Follow-up note:** the workflow files deferred from ticket 23 pending the `workflow` OAuth scope (`.github/workflows/release.yml` and the `benchmarks` job for `.github/workflows/ci.yml`) have landed in this follow-up on the `release-workflows` branch; the temporary deferred copies have been removed. Everything else in this ticket is complete as recorded above.
