# Scope external secrets per stack by label

A **Stack** selects its **External Secrets** with the `composeflux.external-secrets.path` label: a comma-separated list of provider paths. ComposeFlux fetches only those paths for that stack's Compose environment. A stack without the label receives no external secrets; this is a deliberate breaking change from fetching every globally configured path for every stack, because fetching all secrets for every stack defeats least privilege. When a key exists in more than one path, the last path wins, matching the previous multi-path fetch behavior and overlay source order.

Bitwarden Secrets Manager has no path hierarchy. For Bitwarden the label is only an opt-in to fetch the configured project; path values are ignored and `BITWARDEN_PROJECT_ID` remains the scope. Conflicting label values on services in one stack are rejected.

## Considered Options

- Keep the old global fetch as a fallback for stacks without the label: rejected because every stack would still receive every configured secret.
- Provider-specific labels: rejected because stack configuration would depend on the provider; path-based providers share one label and Bitwarden treats it as an opt-in.
- First path wins on duplicate keys: rejected because later paths already overrode earlier ones in the previous multi-path fetch and in overlay source order.
