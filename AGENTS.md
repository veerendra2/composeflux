# ComposeFlux — Agent Guidelines

## Project Overview

ComposeFlux is a Go application implementing a GitOps reconciliation loop for Docker Compose stacks. It polls a Git repository, detects changes via Git diff and Compose project dependency trees, and deploys/prunes stacks using the native Docker Compose SDK.

**Module**: `github.com/veerendra2/composeflux` · **Go version**: 1.27 (CGO enabled — Bitwarden SDK uses cgo FFI into Rust)

## Domain Language and Decisions

- Read [`GLOSSARY.md`](GLOSSARY.md) first and use its terms in docs, issues, and replies (e.g. **Stack**, **Git Sync**, **Encrypted Secrets**). Log messages do not need exact capitalization. Do not use the listed `_Avoid_` words.
- Read the relevant ADR in [`docs/adr/`](docs/adr/) before changing behavior it covers. Do not reopen a recorded decision without a new requirement or a concrete conflict.
- Update `GLOSSARY.md` when a term is introduced or renamed (definitions only, no implementation detail). Propose a new ADR only when a decision is hard to reverse, surprising without context, and a real trade-off; keep it to a short paragraph.
- Before writing or approving a doc, glossary, or ADR claim, read the code that proves it; [`CODING_STANDARDS.md`](CODING_STANDARDS.md) lists the review rules.

## Repository Layout

```
cmd/composeflux/        # CLI subcommands (run, sync) setup via kong
cmd/playground/         # Dev scratch area
internal/reconcile/     # Core reconciliation loop, Git sync, health checks, prune logic
pkg/dockercompose/      # Docker & Compose SDK wrapper
pkg/gitrepo/            # Git repository client (go-git wrapper)
pkg/encryptedsecrets/   # Encrypted secret providers (Age; optional)
pkg/externalsecrets/    # External secret providers (Bitwarden, Infisical; optional)
docs/                   # MkDocs documentation (docs/internal/ excluded from the site)
```

## Communication

- Write for a busy maintainer: short, plain, lead with the point. No filler or marketing tone.
- State the recommendation and reason in one line. Call out behavior changes and risks plainly.

## Build, Lint, Test Commands

The project uses [Task](https://taskfile.dev/) (`Taskfile.yml`):

```bash
task build   # binary to dist/composeflux
task fmt     # go fmt ./...
task lint    # golangci-lint run --timeout 3m
task test    # go test -race ./...
task fix     # go fix modernizers; apply and commit when check reports drift
task check   # go fix drift + lint + race tests; the pre-push gate
task hooks   # enable .githooks (run once per clone)
```

Tasks pin the Go toolchain to the `go.mod` version. Run `task check`, not bare `go`/`golangci-lint`: newer host Go releases fail the Bitwarden cgo build.

Focused specs: `go test ./internal/reconcile -ginkgo.focus "GitSync"`.

## Testing

- Use Ginkgo v2 + Gomega (`DescribeTable` for input/output variations). Each tested package has one `suite_test.go` with `RunSpecs` and its `//go:generate` directives.
- Mock interfaces with gomock. Regenerate with `go generate ./...`; never edit `mock_*_test.go` by hand.
- Tests must be deterministic and independent (`GinkgoT().TempDir()`, `GinkgoT().Setenv`, `DeferCleanup`). Never require a Docker daemon, network, or real secret providers; use local Git repositories and `httptest`.
- `pkg/gitrepo` and `cmd/composeflux` tests need `git` on `PATH`. `internal/reconcile` tests share the `fixture` in `helpers_test.go`.
- Add or update focused tests for core reconciliation behavior. Skip tests for trivial logging, lifecycle, or CLI plumbing. Refactor production code only for testability when no test is otherwise possible, and ask first.

## Project Rules

Do not reopen these without a new requirement or concrete conflict. Larger decisions are in [`docs/adr/`](docs/adr/).

- **Keep it small**: no folder restructuring, speculative abstractions, cosmetic refactors, or splitting functions only to shorten them.
- **Surgical diffs**: preserve existing behavior and CLI contracts.
- **Retries**: keep the existing pending-Git retry. No new retry queue or persistence without approval (ADR 0002).
- **Validate before side effects**: require `GIT_INTERVAL > 0`, nonnegative health/prune intervals, and a valid image-update cron before initializing clients.
- **Cron lifecycle**: skip overlapping image-update jobs; wait for active jobs before `Run` returns and clients close; recheck cancellation after taking the reconciliation mutex.
- **SDK limits**: Bitwarden calls take no context, and the Infisical constructor context does not bound individual requests. Do not claim request deadlines or wrap blocking calls in abandoned goroutines.
- **Dependency boundaries**: keep missing in-repository bind sources so Git deletions match; do not track external host paths. Directory-secret caching must avoid repeated decryption but still reapply cached values to every source-load environment that visits the directory.
- **Deferred**: build-argument dependency tracking ([#74](https://github.com/veerendra2/composeflux/issues/74)). Remote-request timeout changes need approval.

## Code Style

- Run `go fmt`, `go vet`, and `task lint` on changed code. Imports in three groups (stdlib / third-party / module); aliases only for conflicts; no dot imports.
- **Interfaces and DI**: each integration package exposes an exported `Client` interface and an unexported struct; `Reconciler` holds interfaces only. `New(...)` does all initialization and returns `(Interface, error)`; initializers return cleanup funcs.
- **Config**: `kong` tags hold flag, env var, default, and help; embed shared config with `embed:""`; `yaml` tags (`go.yaml.in/yaml/v4`) for `stack.yml`.
- **Errors**: wrap with `%w`; compare sentinels with `errors.Is`; warn and continue inside reconciliation loops; fatal only at the `cmd` layer. Never `panic` in `internal/` or `pkg/`.
- **Logging**: `log/slog` only, never `logrus` or `fmt.Println`. The Docker SDK's logrus is bridged in `pkg/dockercompose/logger.go`.
  - Common keys (non-exhaustive): `stack_name`, `stack_path`, `error`, `path`, `signal`.
  - Levels: `Debug` for internals and intentional skips; `Info` for lifecycle and outcomes; `Warn` for recoverable per-stack failures; `Error` once at the outer boundary; inner per-stack `Warn`s may precede it.
  - Messages: "Failed to X", no filler.
- **Context**: first parameter on I/O functions; bound external calls with `context.WithTimeout` and `defer cancel()`; handle `ctx.Done()` in loops.
- **Concurrency**: lock `reconcileMu` first in `GitSync`, `UpdateImages`, `ReconcileHealth`, and `PruneResources`. Do not initialize mutexes in `New()`.
- **Resources**: `defer` close/stop; guard nil pointers and map lookups; avoid goroutine leaks.
- Verify edge cases (path traversal, separators, `go-git`, `docker/compose`) against official docs.

## CI and Build

- `ci.yml` runs `golangci-lint` and `go test -race ./...` on PRs and `main`; `release.yml` publishes multi-arch images on `v*.*.*` tags.
- CGO is required (`CGO_ENABLED=1`) for the Bitwarden SDK. Version info is injected via `-ldflags`.
- Internal notes go under `docs/internal/`, which stays in MkDocs `exclude_docs`. `task compose` needs an untracked local `compose-dev.yml`.

## Agent skills

### Issue tracker

Issues and specs live as GitHub issues in `veerendra2/composeflux`; agent task tickets for an existing issue are its sub-issues. See `docs/agents/issue-tracker.md`.

### Triage labels

Default canonical triage labels (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.