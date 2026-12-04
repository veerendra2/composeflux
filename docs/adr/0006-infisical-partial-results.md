# Infisical keeps partial results

When several Infisical secret paths are configured and some fail, ComposeFlux keeps the values from the paths that succeeded and logs a warning per failed path. It fails only if every path fails. This best-effort policy is intentional: one broken path should not take down every stack.

## Considered Options

- Fail if any path fails: rejected because a single bad path would block all deployments.
