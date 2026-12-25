# No applied-revision persistence and no retry queue

ComposeFlux stores no record of which Git revision was deployed. Failed deployments in a periodic **Git Sync** are retried on the next Git interval (the existing pending-Git retry), and there is no other retry queue. When a `Build` succeeded and the following deploy failed, the in-memory pending retry remembers that built digest so a retry can rebuild if the desired digest changed meanwhile. A deploy that skipped `Build` does not record the desired digest as built; it retains any previously remembered built digest, including one observed from containers, so a desired-digest change still rebuilds if one is known. Nothing is persisted across restarts. A crash after the **Local Git Repository** is updated but before deployment finishes leaves running containers with a missing or stale configuration digest when the pulled change alters rendered service configuration (including build configuration), so Drift detection redeploys the stack on startup or the next **Git Sync**. Changes that do not alter rendered services, such as edits only to Dockerfile or build-context contents, are not covered by Drift. An image pull that succeeds while the deployment fails likewise does not change the rendered configuration digest, so Drift does not cover it; operators correct the Compose configuration and run `composeflux apply --force` (a **Force Sync**).

## Considered Options

- Persist the applied revision and reconcile against it: rejected because it adds state to a stateless daemon.
- Retry failed deployments automatically: rejected because it adds a second retry mechanism and can repeat a bad deployment.

## Consequences

Crash-after-pull configuration Drift is recovered automatically by Drift detection on startup or the next **Git Sync** when the pulled change alters rendered services. A stack whose image pull succeeded but deployment failed, or whose changed files do not alter rendered services, still needs manual recovery with `composeflux apply --force`. Do not add persistence or automatic image-deployment retries without explicit maintainer approval.
