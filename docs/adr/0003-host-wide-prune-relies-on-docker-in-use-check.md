# Resource Prune is host-wide and relies on Docker's in-use check

**Resource Prune** covers the whole Docker host, not only ComposeFlux stacks. Images use `dangling=false`, so unused tagged images are removed; Docker refuses to delete any image referenced by a container, running or stopped. Volumes are anonymous-only, networks and build cache are pruned, and containers are never pruned because that would delete exited-0 **Init Services**. **Resource Prune** does not depend on stack health or suspension.

## Considered Options

- Gate **Resource Prune** on every stack being healthy: rejected because one unhealthy stack blocked all pruning (issue #84).
- Reimplement reference tracking, or scope by label or stack: rejected because Docker already protects in-use resources.
- Limit **Resource Prune** to untagged images: rejected because old tagged images such as `app:v1.0.0` never matched.

## Consequences

Pulled but unused images belonging to non-ComposeFlux workloads are removed. A stack that is down when **Resource Prune** runs has its images removed and re-pulled on next deploy. Stack removal is also host-wide: two ComposeFlux instances on one Docker host would remove each other's stacks, so each instance needs its own host.
