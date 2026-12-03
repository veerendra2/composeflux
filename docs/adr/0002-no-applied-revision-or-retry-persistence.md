# No applied-revision persistence and no retry queue

ComposeFlux stores no record of which Git revision was deployed, and has no retry queue beyond the existing pending-Git retry. A crash after the **Local Git Repository** is updated but before deployment finishes, or an image pull that succeeds while deployment fails, can leave healthy stacks on older configuration. Operators correct the Compose configuration and run `composeflux sync` (a **Force Sync**).

## Considered Options

- Persist the applied revision and reconcile against it: rejected because it adds state to a stateless daemon.
- Retry failed deployments automatically: rejected because it adds a second retry mechanism and can repeat a bad deployment.

## Consequences

Recovery from a partial deployment is manual. Do not add persistence or automatic image-deployment retries without explicit maintainer approval.
