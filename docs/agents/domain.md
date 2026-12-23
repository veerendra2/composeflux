# Domain Docs

ComposeFlux is a single-context repository. Read the root glossary and relevant ADRs before exploring an area.

## Before exploring

- **`GLOSSARY.md`** at the repository root defines domain terms. Use its terms in docs, issues, and replies; log messages do not need exact capitalization. Do not use the listed `_Avoid_` words.
- **`docs/adr/`** holds architectural decisions. Read the ADRs that touch the area you are about to change.

## Repository layout

One glossary and one ADR directory live at the repository root:

```
/
├── GLOSSARY.md
├── docs/adr/
├── cmd/composeflux/        # CLI subcommands
├── internal/reconcile/     # Core reconciliation loop
└── pkg/                    # Integration package clients
```

If a concept is missing from `GLOSSARY.md` or a decision changes an ADR, update or propose it per `AGENTS.md` rather than inventing language or silently contradicting the decision.

## Flag ADR conflicts

If your output contradicts an existing ADR, surface it explicitly rather than silently overriding:

> _Contradicts ADR-0002 (no applied-revision persistence), but worth reopening because…_
