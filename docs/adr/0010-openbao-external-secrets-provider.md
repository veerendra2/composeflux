# OpenBao uses the official API client and KV v2 paths

OpenBao is a third **External Secrets** provider behind `pkg/externalsecrets.Client`. It uses the official `github.com/openbao/openbao/api/v2` client, reads KV v2 entries at comma-separated paths, and supports token, AppRole, and Kubernetes auth. Later paths override earlier ones, and partial failures keep the paths that succeeded (same policy as ADR 0006). AppRole and Kubernetes logins renew their token in the background and log in again when renewal ends; token auth is a static credential.

## Considered Options

- Minimal `net/http` client: rejected because it would reimplement TLS configuration, auth login payloads, and token renewal.
- KV v1 support: deferred because OpenBao mounts KV v2 by default and v1 needs a separate read shape.
