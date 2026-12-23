# Infisical keeps partial results

When several Infisical secret paths are configured and some fail, ComposeFlux keeps the values from the paths that succeeded and logs a warning per failed path. It fails only if every path fails. This best-effort policy is intentional: one broken path should not take down every stack.

A partial result is reported as an incomplete snapshot. During **Git Sync**, an incomplete snapshot prevents **Drift** alone from selecting a **Stack** for deployment, so healthy containers are not replaced with missing or fallback secret values. Other selection reasons (new, unhealthy, retry, force, or a Git change) still deploy with the best-effort snapshot. **Health Reconciliation** and **Image Update** continue to use best-effort values.

## Considered Options

- Fail if any path fails: rejected because a single bad path would block all deployments.
