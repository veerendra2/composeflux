# Initial Git Sync failures are logged and retried

Only failures before the reconciliation loop starts fail startup and exit: configuration validation, secrets client construction, **Deploy Key** fetch or write, Git and Docker Compose client construction, and the Docker version check. A failed initial **Git Sync** is logged and the daemon enters its normal reconciliation loop, so health reconciliation, image updates, and pruning still run. The pending **Git Sync** state keeps the next Git interval retrying through the existing pending-Git retry. Failures before deployment keep changes pulled during the failed pass and pending force state. Once `deployStacks` runs, even when it returns an error, `clear(pending.changes)`, `pending.force = false`, and `pending.retryStacks = failedStacks` execute; a prune failure happens after that reset.

Every failure inside a **Reconciliation Pass** is treated the same way, whether it is a Git pull, network, or authentication error, an unreadable or malformed `stack.yml`, a secrets fetch or decryption error, a Docker state listing error, a per-stack load, build, or deploy failure, or a prune failure. Per-stack build or deploy failures and ordinary per-stack load failures warn and continue. An encrypted-secrets load failure aborts stack selection before deployment: the pass logs a warning and returns. An unreadable or malformed existing `stack.yml` stops the current pass, while a missing one is accepted. Outcome logs report deployed, failed, load-failed, and intentionally skipped stacks separately, and use warning severity if any stack fails.

## Considered Options

- Exit on an initial **Git Sync** failure: rejected because a transient Git or provider outage, or one broken stack, crashloops the daemon and prevents pending retries and other passes from running.
- Classify in-pass errors with per-category sentinel errors to decide which exit: rejected because it adds error categories and exit paths without a requirement; every in-pass failure is recoverable through the next interval's pending retry.
- Exit on any periodic error: rejected because a transient Git or provider outage should not kill the daemon.
- Add a retry queue or persist applied revisions: rejected under ADR 0002; the pending-Git retry remains the only retry mechanism.
- Substitute empty values for an unreadable `stack.yml`: rejected because it would silently change environment variables and startup order.
