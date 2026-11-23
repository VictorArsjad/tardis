# 03: Connection config

**What to build:** A user connects the way they would with redis-cli: flags, a `redis://`/`rediss://` URL, or `REDIS_URL` and `REDISCLI_AUTH`, with TLS and ACL auth. A bad connection prints one line and exits non-zero without starting the UI. `tardis --version` prints the logo.

**Blocked by:** 01 (Walking skeleton (M0 spike))

**Status:** ready-for-agent

- [ ] Flags `-h -p -a --user -n --tls --cacert --insecure --readonly --version` are parsed (CONN-2, CONN-10). `--readonly` is only stored here; ticket 20 acts on it.
- [ ] A positional URL is accepted; `rediss://` implies TLS (CONN-3).
- [ ] Precedence, highest first: flags, positional URL, `REDIS_URL`, defaults `127.0.0.1:6379` db0. `REDISCLI_AUTH` fills the password when none is given (CONN-4). Table-driven tests cover the resolution function (args + env map → config or error).
- [ ] Password-only and ACL user + password auth both work (CONN-5).
- [ ] `-a` prints a stderr warning that the password is visible in the process list (CONN-11).
- [ ] Refused, timeout, auth and TLS failures print a one-line error and exit non-zero; the UI does not start (CONN-9).
- [ ] The selected database is shown in the header (AC-1). `-n 2` sends `SELECT 2`.
- [ ] `--version` prints the ANSI Shadow logo, the long name and the version; on an ASCII-only terminal it prints `tardis v<version>` (PRD mockup h).
- [ ] The password never appears in the command log, the command bar or any error text (NFR-12, CMD-6).
- [ ] Integration tests: AC-1 against the TLS server with `--cacert`, AC-2 with URL and `REDIS_URL`.
- [ ] `make check` passes.
