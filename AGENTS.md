# tardis

Terminal Access for Remote DIctionary Server: a lightweight Go terminal UI for Redis, inspired by k9s.

- What to build: `docs/PRD.md` (requirement IDs like `KEYS-11`, acceptance criteria `AC-n`, milestones M0–M4).
- Vocabulary: `GLOSSARY.md`. Use its terms in code, tests, tickets and commits.
- Decisions: `docs/adr/`. Don't contradict an ADR silently.

## Definition of done

- `make check` passes before you say a change is done. Paste the failing output if it doesn't.
- New behaviour gets a test named after its requirement or AC ID (`TestAC13_...`). See `docs/adr/0004-regression-test-layers.md` for which layer.
- A bug fix starts with a test that fails on the bug.
- Never delete, skip or weaken a test to make the gate pass. If a test looks wrong, stop and say why.
- Regenerate golden files (`go test ./... -update`) only when the screen change is intended, and say so in the commit message.

## Agent skills

### Issue tracker

Issues and specs are local markdown files under `.scratch/<feature>/`. See `docs/agents/issue-tracker.md`.

### Triage labels

Default five labels (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`), recorded as a `Status:` line in each issue file. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
