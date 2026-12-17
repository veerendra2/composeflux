# No applied-revision persistence and no retry queue

ComposeFlux stores no record of which Git revision was deployed. Failed deployments in a periodic **Git Sync** are retried on the next Git interval (the existing pending-Git retry), and there is no other retry queue. Two cases stay manual: a crash after the **Local Git Repository** is updated but before deployment finishes, and an image pull that succeeds while the deployment fails. Both can leave healthy stacks on older configuration. Operators correct the Compose configuration and run `composeflux sync --force` (a **Force Sync**).

## Considered Options

- Persist the applied revision and reconcile against it: rejected because it adds state to a stateless daemon.
- Retry failed deployments automatically: rejected because it adds a second retry mechanism and can repeat a bad deployment.

## Consequences

Recovery from a crash mid-sync or from a failed image-update deployment is manual. Do not add persistence or automatic image-deployment retries without explicit maintainer approval.
