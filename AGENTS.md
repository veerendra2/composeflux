# ComposeFlux — Agent Guidelines

## Project Overview

ComposeFlux is a Go application implementing a GitOps reconciliation loop for Docker Compose stacks. It polls a Git repository, detects changes via Git diff and Compose project dependency trees, and deploys/prunes stacks using the native Docker Compose SDK.

**Module**: `github.com/veerendra2/composeflux` · **Go version**: 1.27 (CGO enabled — Bitwarden SDK uses cgo FFI into Rust)

## Domain Language and Decisions

- Read [`GLOSSARY.md`](GLOSSARY.md) first and use its terms in code, logs, docs, and replies (e.g. **Stack**, **Git Sync**, **Encrypted Secrets**). Do not use the listed `_Avoid_` words.
- Read the relevant ADR in [`docs/adr/`](docs/adr/) before changing behavior it covers. Do not reopen a recorded decision without a new requirement or a concrete conflict.
- Update `GLOSSARY.md` when a term is introduced or renamed (definitions only, no implementation detail). Propose a new ADR only when a decision is hard to reverse, surprising without context, and a real trade-off; keep it to a short paragraph.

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

- Write for a busy maintainer: short, plain, and easy to understand on one read.
- Lead with the point. Say what you did, what it means, and what comes next.
- Prefer everyday words over jargon, and explain a technical term the first time it matters.
- Use a small table, numbered list, or before/after example when it is clearer than a paragraph.
- State the recommendation and the reason in one line. Do not list every option unless the choice is real.
- Call out behavior changes and risks plainly. No filler, no marketing tone.

## Build, Lint, Test Commands

The project uses [Task](https://taskfile.dev/) (`Taskfile.yml`):

```bash
task build          # Compile binary to dist/composeflux (injects version via ldflags)
task run            # go run ./cmd/composeflux (runs vet first)
task fmt            # go fmt ./...
task vet            # go vet ./...
task lint           # golangci-lint run --timeout 3m
task test           # go test -race ./...
task security       # govulncheck ./...
task all            # fmt + lint + vet + security + test (full local CI)
task build-docker   # docker build -t composeflux .
task install        # Install govulncheck and golangci-lint
```

Focused specs: `go test ./internal/reconcile -ginkgo.focus "GitSync"`; coverage: `go test ./... -coverprofile=coverage.out && go tool cover -func=coverage.out`.

## Testing

- Use Ginkgo v2 + Gomega (`Describe`/`Context`/`It`, `DescribeTable` for input/output variations). Each tested package has one `suite_test.go` with the `RunSpecs` entry point and its `//go:generate` directives.
- Mock interfaces with gomock. Generated mocks live in `mock_*_test.go`; regenerate them with `go generate ./...` (`mockgen` is declared as a `tool` in `go.mod`). Never edit generated mocks by hand.
- Tests must be deterministic and independent: use `GinkgoT().TempDir()`, `GinkgoT().Setenv`, and `DeferCleanup` instead of shared state, and never require a Docker daemon, network access, or real secret providers. Use local Git repositories and `httptest` servers instead.
- `pkg/gitrepo` and `cmd/composeflux` tests need the `git` binary on `PATH`.
- `internal/reconcile` tests share the `fixture` in `helpers_test.go`, which loads real Compose projects from a temp repo with mocked clients.

---

## Agreed Design Decisions

These policies were confirmed with the maintainer during the September 2026 review.
Preserve them in future changes; do not reopen them unless a new requirement or concrete conflict arises.

- **Keep the implementation small**: Do not change the project folder structure. Split functions only for actual reuse or independently testable logic, not merely to reduce function length. Avoid speculative abstractions and cosmetic refactors.
- **Retries**: Keep the existing pending-Git retry mechanism for now. Do not add another retry mechanism, retry queue, or persistence layer without explicit approval. The existing optional health-reconciliation policy is unchanged.
- **Dependency boundaries**: Retain missing in-repository bind sources so Git deletions of a file or directory contents still match. Do not start tracking external host paths. Directory-secret caching must avoid repeated decryption while reapplying cached values to every source-load environment that visits that directory.
- **Validate before side effects**: Require `GIT_INTERVAL > 0`, nonnegative optional health/prune intervals, and a valid nonempty image-update cron expression before initializing clients.
- **Cron lifecycle**: Skip overlapping image-update jobs with the existing cron wrapper and wait for active jobs before returning from `Run` and closing clients. Recheck cancellation after acquiring the reconciliation mutex, before starting image-update work. Waiting may delay shutdown if a provider call is stuck; a timeout must not close a native client still in use.
- **SDK cancellation limits**: Bitwarden calls do not accept a context. The pinned Infisical v0.8.0 constructor context controls token-refresh lifecycle, not individual secret HTTP requests. Do not claim that passing a context to the constructor enforces request deadlines, or wrap blocking SDK calls in abandoned goroutines.
- **Tests**: Add or update tests for behavior changes, following the Testing section. Refactor production code for testability only when a test cannot be written otherwise, and get maintainer approval first.

Larger decisions live in [`docs/adr/`](docs/adr/); read them before changing the area they cover:

| ADR | Rule |
|---|---|
| [0001](docs/adr/0001-git-owns-the-local-repository.md) | Git wins over local tracked-file changes; no `git clean`, no forced checkout, no stash/merge. |
| [0002](docs/adr/0002-no-applied-revision-or-retry-persistence.md) | No applied-revision persistence or new retry queue; recovery is `composeflux sync`. |
| [0003](docs/adr/0003-host-wide-prune-relies-on-docker-in-use-check.md) | Prune is host-wide, ungated, and trusts Docker's in-use check. |
| [0004](docs/adr/0004-compose-project-name-must-match-stack-directory.md) | Reject projects whose name differs from the stack directory. |
| [0005](docs/adr/0005-suspension-is-read-from-git.md) | Suspension comes from the Git project, never from running containers. |
| [0006](docs/adr/0006-infisical-partial-results.md) | Keep partial Infisical results; fail only if every path fails. |
| [0007](docs/adr/0007-separate-encrypted-and-external-secrets.md) | Encrypted and external secrets stay separate packages. |
| [0008](docs/adr/0008-use-compose-sdk-with-own-include-walker.md) | Compose SDK plus our own include walker for change detection. |
| [0009](docs/adr/0009-failure-policy-initial-sync-exits-periodic-passes-continue.md) | Initial sync errors exit; periodic failures log and continue. |

Build-argument dependency tracking is explicitly deferred to [issue #74](https://github.com/veerendra2/composeflux/issues/74);
do not implement it as part of the current cleanup. Remote-request timeout changes still require implementation approval.

## Implementation Principles

- **Surgical & simple**: Minimal, readable, production-ready diffs. No unneeded abstractions, single-implementation interfaces, or premature options/scaffolding.
- **Preserve functionality**: Never break existing behavior or CLI contracts.
- **Verify edge cases & docs**: Cross-check edge cases against official library/platform documentation (e.g., `go-git`, `docker/compose`, `filepath.Rel` traversal behavior, OS path separators).
- **Bug & leak prevention**: Clean up resources (`defer cancel()`, `defer file.Close()`, `defer ticker.Stop()`); watch for goroutine leaks, unbounded allocation, unhandled errors in loop `select` cases; guard nil references, map lookups, and pointer dereferences.

## Code Style

**Formatting**: `go fmt ./...` before committing; run `go vet ./...` and `task lint` on modified code.

**Imports** — three groups separated by blank lines (stdlib / third-party / internal module); aliases only to resolve conflicts (`mobyClient`, `dockerconfigtypes`, `infisical`); no dot imports.

**Naming conventions**:

| Element | Convention | Example |
|---|---|---|
| Variables, fields | `camelCase` | `stackPath`, `gitInterval` |
| Exported / unexported functions | `PascalCase` / `camelCase` | `Deploy()`, `discoverComposeStack()` |
| Structs, interfaces, exported constants | `PascalCase` | `Reconciler`, `Client`, `LabelManaged` |
| Unexported constants | `camelCase` | `appName` |
| Files | `snake_case.go` | `deploy.go`, `bitwarden.go` |
| Receiver names | Short (1–2 letters) | `r` for `*Reconciler`, `c` for `*client` |
| Type aliases | `PascalCase` | `type StackStateMap map[string]StackInfo` |

**Interfaces & DI**: Each integration package (`encryptedsecrets`, `externalsecrets`, `gitrepo`, `dockercompose`) exposes an exported `Client` interface and an unexported concrete struct; `Reconciler` holds interface types only. Constructors (`New(...)`) perform all initialisation (auth, connection, validation) and return `(Interface, error)` or `(*Type, error)`; initializers return cleanup funcs alongside errors (see `InitClients` pattern).

**Structs & configuration**: `kong` struct tags carry CLI flag name, env var, default, and help text in one place; embed shared config with `embed:""` across subcommands; `yaml` struct tags (library: `go.yaml.in/yaml/v4`) for file-based config (`stack.yml`).

**Error handling** (in order of precedence):

```go
return nil, fmt.Errorf("failed to clone: %w", err)                      // 1. Wrap with context
if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) { ... }      // 2. Sentinel comparison
slog.Error("Failed to create client", "provider", name, "error", err)   // 3. Log structured, then return
slog.Warn("Failed to deploy stack", "stack_name", name, "error", err)   // 4. Warn and continue in reconciliation loops (non-fatal)
ctx.FatalIfErrorf(ctx.Run())                                            // 5. Fatal only at cmd layer
```

- Never `panic` in `internal/` or `pkg/`.

**Logging** — use `log/slog` throughout (never `logrus` or `fmt.Println`), with structured key-value pairs and these conventions:

- Keys: `stack_name`, `stack_path`, `error`, `path` (generic paths) — do not shorten `stack_name` to `stack`.
- Levels: `Debug` for internals and intentional skips (suspended, excluded); `Info` for lifecycle events and outcomes; `Warn` for recoverable per-stack/per-resource failures that continue; `Error` reserved for whole-operation failures logged once at the boundary (`run.go` loop, cmd init) — do not double-log the same failure at `Error` in inner and caller layers.
- Messages: "Failed to X" (not "Unable to X"), no filler ("Failed to deploy stack").
- The Docker SDK uses logrus internally; it is bridged to slog in `pkg/dockercompose/logger.go` — do not add new logrus dependencies.

**Context usage**: `context.Context` is always the first parameter on I/O functions; bound external calls with `context.WithTimeout` and always `defer cancel()`; handle `ctx.Done()` in long-running loops (graceful shutdown via `signal.NotifyContext`).

**Concurrency**: `reconcileMu sync.Mutex` serializes `GitSync`, `UpdateImages`, `ReconcileHealth`, and `PruneResources` — lock it as the first action in each method. `sync.Mutex`/`sync.RWMutex` zero values are ready to use; do not initialise them explicitly in `New()`.

---

## CI / GitHub Actions

- **`ci.yml`**: Runs `golangci-lint` and `go test -race ./...` on pull requests and pushes to `main`, and uploads coverage to Codecov (`CODECOV_TOKEN` secret) for the README badge. Run `task lint` and `task test` locally before opening a PR.
- **`release.yml`**: Builds and pushes multi-arch images (`linux/amd64`, `linux/arm64`) to `ghcr.io` on semver tags (`v*.*.*`).

Internal engineering and research notes belong under `docs/internal/`; keep it covered by MkDocs `exclude_docs` and out of site navigation.

## Docker / Build Notes

- CGO is enabled (`CGO_ENABLED=1`) for the Bitwarden SDK (Rust FFI).
- Multi-stage Dockerfile: `golang:1.27` builder → `gcr.io/distroless/static-debian13` final image.
- Version info injected at link time via `-ldflags` (git tag, commit SHA, branch, build date).
- Local dev: `task compose` expects a local `compose-dev.yml` file, which is not tracked in this repository.