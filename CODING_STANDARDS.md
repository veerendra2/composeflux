# Coding Standards

Judgement calls for review. Mechanical rules (formatting, lint, tests) are enforced by `task check` and CI, not here.

## Claims must be verified

- Every behavioral claim in `GLOSSARY.md`, `docs/adr/`, `docs/`, and `README.md` cites the code that proves it. Read that code before writing or approving the claim.
- Check scope words against the code: "a service" versus the whole **Stack**, "an instance" versus the whole Docker host, "retried" versus "recovered manually".
- A glossary or ADR statement the code contradicts is a bug, even when the code change is correct.

## Log changes

- A changed log message or key is a breaking change for alerts and dashboards. Name it in the PR body.
- A log-level change (for example Info to Debug) lists every case it hides. Check that an error or a real change cannot land on the quiet path.
