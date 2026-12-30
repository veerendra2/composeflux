# Initial Git Sync failures are logged and retried

Only failures before the reconciliation loop starts fail startup and exit: configuration validation (including absolute or escaping `STACK_PATH` and `STACK_CONFIG_FILE` paths), secrets client construction, **Deploy Key** fetch or write, Git and Docker Compose client construction, and the Docker version check. A failed initial **Git Sync** is logged at the boundary and the daemon enters its normal reconciliation loop, so **Health Reconciliation**, **Image Update**, and **Resource Prune** still run.

Retry behavior depends on the failure:

| Trigger / failure | Pass behavior | Retried on next Git tick? |
| --- | --- | --- |
| Git Pull network/auth/transport error | Stops pass; boundary log | Yes — pending state retained; full **Git Sync** retry every tick |
| Global `stack.yml` unreadable/malformed or config-path error | Stops pass; boundary log | No — pending state discarded; waits for next Git commit |
| Config-tree discovery/root failure | Stops pass; boundary log | No — pending state discarded; waits for next Git commit |
| Docker `List`/`Ps` stack-state listing or shared **External Secrets** load error | Stops pass; boundary log | Yes — pending state retained |
| **Encrypted Secrets** abort | Selection aborts before deploy; **Git Sync** logs a warning and returns the error to the boundary Error log | Yes — pending state retained |
| Per-stack Compose load failure | Warns, skips that **Stack**, others continue | No — clears after deployment; later Git change only |
| Per-stack build failure | Warns; failed **Stack** marked rebuild; others continue | Yes — only failed **Stacks** via `retryStacks` |
| Per-stack deploy failure | Warns; failed **Stack** marked no-rebuild; others continue | Yes — only failed **Stacks** via `retryStacks` |
| **Stack Prune** failure for a removed **Stack** | Warns; pending flag stays set | Yes — full pass retry, including **Stack Prune**; removed **Stacks** re-derived |
| **Health Reconciliation** failure | Pass-level errors (Docker `List`/`Ps`, config tree, shared secrets, **Encrypted Secrets**) return to the boundary Error log; per-stack failures warn and continue on the health interval | No |
| **Image Update** check/pull failure | Per-stack load, check, pull, and redeploy failures warn and continue; pass-level config-tree, shared-secrets, and **Encrypted Secrets** errors return to the boundary Error log | No Git-tick retry; next image-update cron rechecks; pull-ok/redeploy-failed manual per ADR 0002 |
| Missing `stack.yml` | Treated as empty config | n/a |
| Static validation / pre-loop init failure | Exits non-zero before loop | n/a |

Failures loading the config tree (`sourceRoots`, `loadStackConfig`/`stackConfigPath`, `discoverComposeStacks`) discard pending **Git Sync** state and return the error; the failure points distinguish them structurally without per-category sentinel errors. The next Git tick uses the normal `HasUpdates` check, and a fix pushed as a new Git commit is applied then. A **Stack Configuration** change matches every loadable **Stack**'s dependency paths, so all **Stacks** are re-selected once it becomes valid. Failures from Git `Pull` transport/network/auth, Docker `List`/`Ps` stack-state listing, shared **External Secrets** loading, and **Encrypted Secrets** aborts keep pending changes and pending force state and retry on the next Git tick; a Docker `List` or `Ps` error stops the pass.

Per-stack Compose load failures in stack selection warn and skip that **Stack** without adding it to `retryStacks`; pending state clears once deployment starts. Once `deployStacks` runs, even when it returns an error, `clear(pending.changes)`, `pending.force = false`, and `pending.retryStacks = failedStacks` execute; build failures are marked for rebuild and deploy failures are not. A **Stack Prune** failure happens after that reset and keeps `pendingGitSync` non-nil, so the next Git tick re-runs the full pass and re-derives removed **Stacks** from Docker `List` versus Git directories.

Per-stack **Image Update** check/pull failures are not Git-tick pending retries: the next image-update cron run rechecks and retries the pull if the update is still pending. A pull that succeeds while redeploy fails stays manual per ADR 0002. **Health Reconciliation** failures stay on the health interval and do not affect pending **Git Sync** state; pass-level errors return to the boundary Error log while per-stack failures warn and continue. A missing `stack.yml` remains accepted, **Suspended Stacks** remain skipped, and shutdown cancellation is unchanged. Outcome logs report deployed, failed, load-failed, and intentionally skipped **Stacks** separately, and use warning severity if any **Stack** fails.

## Considered Options

- Exit on an initial **Git Sync** failure: rejected because a transient Git or provider outage, or one broken stack, crashloops the daemon and prevents pending retries and other passes from running.
- Treat every in-pass failure identically or classify them with per-category sentinel errors: rejected because config-tree failures must wait for a Git change while transient Git, Docker, and secrets failures must retry on the next tick; the failure points already distinguish them structurally, so no sentinel categories are needed.
- Retry config-tree failures on every Git tick: rejected because only a Git commit can fix them and retrying spams logs.
- Exit on any periodic error: rejected because a transient Git or provider outage should not kill the daemon.
- Add a retry queue or persist applied revisions: rejected under ADR 0002; the pending-Git retry remains the only retry mechanism.
- Substitute empty values for an unreadable `stack.yml`: rejected because it would silently change environment variables and startup order.
