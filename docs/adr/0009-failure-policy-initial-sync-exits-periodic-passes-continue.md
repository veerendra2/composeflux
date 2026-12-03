# Initial sync failure exits; periodic failures are logged

An error from the initial **Git Sync** fails startup and exits. During periodic **Reconciliation Passes**, failures are logged, the affected work is skipped, and the daemon keeps running. Per-stack failures warn and continue. A malformed or unreadable existing `stack.yml` stops the current pass, while a missing one is accepted. Outcome logs report deployed, failed, load-failed, and intentionally skipped stacks separately, and use warning severity if any stack fails.

## Considered Options

- Exit on any periodic error: rejected because a transient Git or provider outage should not kill the daemon.
- Substitute empty values for an unreadable `stack.yml`: rejected because it would silently change environment variables and startup order.
