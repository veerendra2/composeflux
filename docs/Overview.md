# Overview

ComposeFlux is a GitOps continuous deployment tool for Docker Compose. It reconciles Docker stacks on a host from a Git
repository.

## Introduction

ComposeFlux reconciles the Docker stacks located under a path (`STACK_PATH`) in a Git repository, authenticating with a
deploy key. It is standalone: there is no central management service, UI, or database. Managing stacks on a host
therefore means running ComposeFlux on that host and pointing `STACK_PATH` at the directory that holds those stacks.

On startup, when a Git update is detected every `GIT_POLL_INTERVAL`, on pending retries, and during `composeflux apply`,
ComposeFlux:

1. Pulls the Git repository.
2. Finds the stacks affected by the new commits or whose running configuration has drifted from Git.
3. Loads their secrets and deploys them with Docker Compose.
4. Removes stacks whose directories were deleted from Git.

Each **Git Sync** pass selects stacks by **Change Impact**, including Drift: a healthy stack is redeployed when a
managed container's `composeflux.config-hash` label is missing or differs from the desired configuration digest, or
when a desired service with nonzero scale has no container. Services configured with `scale: 0` or
`deploy.replicas: 0` are not expected to have containers. Unmanaged one-off and orphan containers are ignored, and a
stack's management and health are determined from managed containers regardless of container listing order. Healthy
stacks that match are skipped.

## Structure

Stacks are organized into directories under `STACK_PATH`, ideally one directory per server.

### Stack Path

`STACK_PATH` defines where ComposeFlux looks for stacks. The stacks must be flat: ComposeFlux scans that directory for
drift and reconciles the stacks found in it.

The image below shows multiple standalone ComposeFlux instances running on different servers, all pointing at the same
Git repository with different `STACK_PATH` values.

![Multiple ComposeFlux instances pointing at different stack paths](assets/composeflux-overview.png)

### Stacks

A stack is a Docker Compose directory that contains a Compose file and its related configuration, including an optional
Age vault.

```
stacks/                     STACK_PATH
├── stack.yml               optional shared configuration
├── shared.env.age          optional secrets for every stack
├── traefik/
│   ├── compose.yml
│   └── traefik.env.age     optional secrets for this stack
├── nextcloud/
│   └── compose.yml
└── jellyfin/
    └── docker-compose.yml
```

During reconciliation, ComposeFlux lists the directories in `STACK_PATH` and looks for `compose.yaml`, `compose.yml`,
`docker-compose.yml`, or `docker-compose.yaml`, plus a matching override file. Directories without a Compose file are
ignored. Discovery is one level deep: nested directories are not scanned on their own. A stack can still be
[modularized or include](https://docs.docker.com/reference/compose-file/include/) another Compose file, provided the
referenced files are inside the same repository, where changes to them trigger reconciliation. Remote includes (Git or
OCI) are passed to Compose when the project is loaded, so they can affect the deployed project, but ComposeFlux does not
track them: a change to a remote include does not trigger a deployment, and secrets in the remote location are not
loaded. Paths that escape the repository are rejected.

Deleting a stack directory from Git removes the stack with `docker compose down`: its containers and networks are
removed, and its named volumes are kept. This also applies to suspended stacks.

!!! warning "Compose changes rebuild images"

    When a stack builds an image, changing any of its Compose source files rebuilds that image before deployment, even
    if the edit did not touch build arguments. This keeps build-time values from going stale, at the cost of some
    unnecessary rebuilds. Changes to `.env`, service `env_file`, `stack.yml`, and secret files are selected as Git
    changes and deploy without a rebuild unless the file is inside a tracked build context. When no earlier reason
    selects a stack, Drift-triggered deploys (for example a rotated external secret or a missing or stale config-hash
    label) rebuild the stack if it builds images. A deployment that skips `Build` on a buildable stack writes the last
    built digest only when it matches the desired digest; otherwise it writes an empty digest, rather than a newly
    desired digest that was never built. An empty digest counts as Drift and triggers a rebuild even when configuration
    is unchanged. The cached built digest refreshes from observed managed container labels unless a local build is
    awaiting a retry. A pending retry remembers a digest built before a failed deploy and rebuilds when the desired
    digest changes; a retry that skipped `Build` keeps any previously known built digest, including one observed from
    containers, but when no built digest is known it does not rebuild on a desired-digest change. Run
    `composeflux apply --force` to redeploy and rebuild every non-suspended stack regardless.

!!! warning "The project name must match the directory name"

    Do not set a `name:` in the Compose file that differs from the stack directory name. ComposeFlux treats the
    directory name as the Compose project name and rejects a project whose resolved name differs.

## Stack configuration

An optional `stack.yml` in `STACK_PATH` controls deployment order and defines environment variables shared by all
stacks. The file name is configurable with `STACK_CONFIG_FILE` and is resolved relative to `STACK_PATH`. Both `STACK_PATH`
and `STACK_CONFIG_FILE` must be relative paths that stay inside the repository or stack path; absolute or `..`-escaping
values fail startup validation, while symlinks are checked at runtime.

```yaml
startup_order:
  - traefik

envs:
  DOMAIN: homeserver.local
  TZ: America/New_York
  ENVIRONMENT: production
```

- `startup_order` lists stacks that must deploy first. The remaining stacks deploy afterwards in no guaranteed order.
- `envs` are available for Compose interpolation in every stack.
- Names in `startup_order` must match directory names. Unknown names are reported in the log and skipped.
- A missing `stack.yml` is allowed. A malformed or unreadable file, or an invalid `STACK_CONFIG_FILE` path, stops the
  current reconciliation pass and is not retried on the next Git tick; it recovers when a later Git commit fixes it.

## Background Operations

### Health reconciliation

Set `HEALTH_RECONCILE_INTERVAL` to enable periodic health checks; they are disabled by default. When enabled,
ComposeFlux redeploys any managed stack that contains an unhealthy managed container; unmanaged containers are
ignored. Git is not pulled for this recovery.

A container is healthy when either of these is true:

- The container is running and its health status is not `unhealthy`.
- The container has exited with code `0` and carries the `composeflux.init: "true"` label, which marks a one-shot or
  init container as an expected exit.

Every other state is unhealthy, including `restarting`, `paused`, `dead`, and `exited` without the init label. A stack
is unhealthy when any of its managed containers is unhealthy. After three consecutive failed deployments, ComposeFlux stops
trying the stack until the next successful Git sync or image update.

### Automatic image updates

Set `IMAGE_UPDATE_SCHEDULE` to a cron expression to check for new images. ComposeFlux compares the local and remote
image digests for each stack. When a newer digest is available, it pulls the images and redeploys the stack. Images
built locally or pinned by digest are skipped, and an image that is missing locally is treated as needing an update.

Add `composeflux.image-update.exclude: "true"` to any service to exclude the stack. If a scheduled check is still
running, the next invocation is skipped.

### Resource pruning

`RESOURCE_PRUNE_INTERVAL` defaults to `24h`. Set it to `0` to disable periodic pruning.

For an immediate **Resource Prune**, run `composeflux prune`. It runs even when `RESOURCE_PRUNE_INTERVAL=0`, requires only Docker
access, and uses the same scope as periodic pruning.

!!! warning "Pruning applies to the whole Docker host"

    Pruning is not limited to ComposeFlux stacks.

    - **Images:** every unused image, tagged or untagged. Docker keeps any image a container uses.
    - **Volumes:** unused anonymous volumes. Named volumes are kept on Docker Engine 23 and later; older versions also
      remove unused named volumes.
    - **Networks:** unused networks, including user-defined networks with no attached container. A stopped stack's
      `external: true` network is removed too, so recreate it before deploying that stack.
    - **Build cache:** all build cache.
    - **Containers:** not pruned.

**Resource Prune** runs whether stacks are healthy, suspended, or stopped. A suspended stack does not block the pass.

## Secrets

ComposeFlux supports two secret sources, which can be used together:

- **Encrypted secrets**: age-encrypted dotenv files (`*.age`) stored in the Git repository and decrypted in memory.
- **External secrets**: Bitwarden Secrets Manager or Infisical. Only one external provider can be configured.

### Encrypted Secrets

!!! note

    Only [age](https://github.com/FiloSottile/age) with passphrase encryption is supported. Files with the `.age`
    extension are discovered automatically and decrypted with `AGE_PASSPHRASE` (`--age-passphrase`).

Encrypted secrets are dotenv files encrypted with a passphrase and committed to the repository. A `.age` file in a stack
directory applies to that stack; a `.age` file in the root of `STACK_PATH` applies to every stack. Decrypted values are
used for Compose interpolation only and are never written to disk.

![Age secret files at the stack root and inside a stack directory](./assets/offline-secrets.png)

See [Encrypted Secrets with Age](how-to-guides/AgeSecrets.md) for the full workflow.

### External secrets

!!! note

    Only [Bitwarden Secrets Manager](https://bitwarden.com/help/secrets-manager-overview/) and
    [Infisical](https://infisical.com/docs) are supported as external providers.

One external provider can be configured at a time. Values are fetched whenever ComposeFlux reconciles a stack. After
changing a secret in the provider, run `composeflux apply` to detect the changed rendered configuration and apply it;
`composeflux apply --force` redeploys every non-suspended stack regardless of Drift.

When Infisical reads only some of its configured paths (ADR 0006), ComposeFlux uses the values it received but treats
the snapshot as incomplete. A Git Sync pass with an incomplete snapshot skips Drift-only deployments so healthy
containers are not replaced with missing or fallback values; stacks selected for another reason still deploy with the
best-effort values.

![ComposeFlux fetching secrets from an external provider](./assets/composeflux-secrets-manager.png)

ComposeFlux does not inject every secret into every container. A value reaches a container only when the Compose service
references it:

```yaml
services:
  app:
    image: myapp:latest
    environment:
      DATABASE_PASSWORD: ${DATABASE_PASSWORD}
```

- [Bitwarden Secrets Manager (How-to Guide)](how-to-guides/Bitwarden.md)
- [Infisical Secrets Manager (How-to Guide)](how-to-guides/Infisical.md)

## Git checkout ownership

!!! warning

    Git is the source of truth for the checkout at `GIT_CLONE_PATH`. Before the startup checkout and before each sync,
    ComposeFlux discards local changes to tracked files and logs the affected paths. This includes changes written by
    containers through bind mounts. Untracked files are preserved, but a file required by the target revision can be
    replaced. Mutable application data must stay outside tracked files.

## Labels

ComposeFlux adds `composeflux.managed`, `composeflux.version`, `composeflux.deployed-at`, and `composeflux.config-hash`
labels to every service during deployment. The config-hash label holds the configuration digest used for Drift
detection: rendered services plus the top-level networks, volumes, secrets, configs, and models they reference,
including resolved secret and config content and contents read from referenced `file:` paths. For a buildable stack, a
deployment that skips `Build` writes the last built digest (or an empty digest when unknown) instead of recording a
desired digest that was never built. The managed label can be used to list stacks:

```bash
docker ps --filter "label=composeflux.managed=true"
```

Besides the labels added by ComposeFlux, services can carry labels that control reconciliation.

### Suspend

`composeflux.health.suspend`

Despite its name, this label suspends the whole stack, not only health checks. When it is set on any service,
ComposeFlux skips Git deployment, health recovery, and image updates for the stack. Remove the label in Git to resume.

```yaml
services:
  actualbudget:
    image: docker.io/actualbudget/actual-server:latest
    labels:
      - composeflux.health.suspend=true
```

### Init

`composeflux.init`

When [health reconciliation](#health-reconciliation) is enabled, a
[one-shot container](https://docs.docker.com/compose/how-tos/init-containers) in a stack can be marked so that
ComposeFlux does not treat its exit as a failure. Add this label to the service.

```yaml
services:
  init-change-ownership: # one-shot container
    image: busybox:latest
    labels:
      - composeflux.init=true # a zero exit code counts as healthy
    volumes:
      - valkey_data:/tmp/change-ownership
    command: chown -R ${PUID}:${PGID} /tmp/change-ownership

  valkey:
    image: valkey/valkey:8-alpine
    depends_on:
      init-change-ownership:
        condition: service_completed_successfully
    volumes:
      - valkey_data:/data

volumes:
  valkey_data:
```

### Exclude Image Update

`composeflux.image-update.exclude`

This label excludes a stack from automatic image updates.

```yaml
services:
  actualbudget:
    image: docker.io/actualbudget/actual-server:latest
    labels:
      - composeflux.image-update.exclude=true
```

## Limitations

- Stack discovery is one level deep.
- No central controller or multi-server orchestration.
- No rolling updates or zero-downtime deployments.
- No built-in monitoring or alerting.
