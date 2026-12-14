# Deferred workflow follow-up

add these via the GitHub web UI (or after `gh auth refresh -s workflow`): create .github/workflows/release.yml with this content, and add this job to ci.yml. Nothing else changes.

- `release.yml` — verbatim content for `.github/workflows/release.yml` (tag-triggered goreleaser release and multi-arch ghcr.io container image).
- `ci-benchmarks-job.yml` — the `benchmarks` job block to add under the top-level `jobs:` mapping in `.github/workflows/ci.yml` (the comment at the top of that file says where it goes).

These files are deferred from ticket 23 pending the `workflow` OAuth scope, which the pushing token lacked; everything else in ticket 23 (goreleaser config, Dockerfile, README, benchmarks, measurements) is in this branch unchanged.
