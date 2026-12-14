# v1 release measurements (ticket 23)

Measured 2026-12-14 on a developer machine: Apple M1 (darwin/arm64),
macOS 26.3.1, Go 1.27.4 (the module targets Go 1.26; see `go.mod`), Docker
via Rancher Desktop (Linux VM, `redis:7.4` test server from
`test/compose.yaml` on `127.0.0.1:16379`). Binary sizes are from a local
`goreleaser release --snapshot --clean` run (version `0.0.1-next`), i.e. the
same stripped, `CGO_ENABLED=0`, `-trimpath` build a tag release produces.

## Binary sizes (AC-21: ≤ ~15 MB)

| Target | Binary bytes | Binary MiB | tar.gz bytes |
|---|---:|---:|---:|
| linux/amd64 | 10,555,552 | 10.07 | 3,970,186 |
| linux/arm64 | 9,896,096 | 9.44 | 3,612,466 |
| darwin/amd64 | 10,789,008 | 10.29 | 4,044,409 |
| darwin/arm64 | 10,134,162 | 9.67 | 3,758,626 |

All four are statically linked and well under the 15 MB budget (NFR-2, NFR-6:
no UPX).

## Idle RSS and CPU (AC-21: RSS ≤ ~30 MB, CPU ~0%)

### darwin/arm64 — native measurement

The native darwin/arm64 binary was run against the compose Redis under a
pty sized 80×24 with `TERM` unset (the same spawn shape as
`scripts/budget.sh`). It connected, rendered the header and command bar
(`PING`, `127.0.0.1:16379`), and was sampled with `ps` for 10 s after a 2 s
settle:

- RSS: 20,672–21,152 KiB over 10 samples (avg 20,936 KiB ≈ 20.4 MiB)
- CPU time: +0.010 s over 10.2 s ≈ **0.10 %** (one 5 s header refresh)

### linux/amd64 — emulated measurement (no amd64 host available)

This machine is arm64, so the linux/amd64 binary ran under QEMU emulation
(`qemu-x86_64`) inside the Rancher Desktop VM. It connected to the compose
Redis (container network) and rendered in the distroless image; numbers
include emulator overhead and are indicative only:

- Distroless container, `docker stats` over 10 s: cgroup memory
  32.4–33.4 MiB (includes page cache, so not RSS); CPU 0.00 % in most
  samples, with brief spikes at the 5 s header refresh.
- Busybox container (same emulated binary, bind-mounted), `/proc/1/status`
  `VmRSS`: 43,140 KiB for the qemu+tardis process, versus 10,864 KiB for a
  qemu+busybox baseline — the difference is dominated by guest pages plus
  the emulator's translation cache, so it is not a native RSS figure.
- CPU ticks (`/proc/1/stat` utime+stime): +6 ticks in 10 s ≈ 0.6 %,
  including emulation overhead.

Honest verdict for AC-21 on linux/amd64: the binary-size budget is verified
exactly; idle CPU is ~0 % modulo emulation; a native amd64 idle-RSS number
was **not** obtainable on this host. The same Go runtime and heap shape as
the darwin/arm64 build (20.4 MiB) makes ≤ 30 MB on native amd64 very likely,
but treat that as inference, not measurement. A native check on an
ubuntu-latest CI runner (or any amd64 machine) is the remaining follow-up.

## Latency (NFR-13, NFR-14 — reported, not gated, ADR-0004)

`go test -tags integration -run '^$' -bench 'BenchmarkAC5_FirstPage|BenchmarkNFR14_OpenKey' -benchtime=3x`
against the compose Redis on loopback, Apple M1:

| Benchmark | ns/op | ms/op | Target |
|---|---:|---:|---|
| First keys page, 1M-key DB (NFR-13) | 3,938,778 | 3.9 | < 200 ms on a LAN |
| Open string key, 16 KiB (NFR-14) | 2,837,958 | 2.8 | < 200 ms |
| Open hash, 200 fields | 1,937,167 | 1.9 | < 200 ms |
| Open list, 200 items | 1,752,542 | 1.8 | < 200 ms |
| Open set, 200 members | 2,019,847 | 2.0 | < 200 ms |
| Open sorted set, 200 members | 3,042,778 | 3.0 | < 200 ms |
| Open stream, 200 entries | 1,901,750 | 1.9 | < 200 ms |

Loopback is faster than a LAN, so these are lower bounds on dialog latency,
not proof of the LAN targets; the deferred benchmarks job in docs/followup/ will report the same benchmarks on every push
once installed in `.github/workflows/ci.yml` (step summary, never gating).
Nothing in the merged tree runs it yet.

## Manual TERM check (A4)

No Kubernetes cluster was reachable from this machine (`kubectl` API at
`127.0.0.1:6443` refused the connection), so a real `kubectl exec` run was
**not** done. Closest checks actually performed:

- darwin/arm64 binary under a pty at 80×24 with `TERM` unset: connected and
  rendered (this is the run the RSS/CPU numbers above came from).
- linux/amd64 binary in the distroless container image (no shell, no
  `TERM`): connected and rendered the header and `PING` command bar.

The real `kubectl debug`/`kubectl exec` steps are written in the README;
verifying them on a cluster remains a manual pre-release check.
