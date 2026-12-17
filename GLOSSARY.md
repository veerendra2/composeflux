# ComposeFlux

ComposeFlux keeps Docker Compose stacks on a host in line with a Git repository, so Git is the source of truth for what runs.

## Language

### Stacks

**Stack**:
A directory under the **Stack Path** holding a Compose file and its related configuration; the group of containers deployed from it. The Compose SDK calls its loaded form a **Compose project**.
_Avoid_: Deployment, app, service group

**Compose project**:
The loaded form of a **Stack** as the Compose SDK sees it. Its name always equals the **Stack** directory name.
_Avoid_: Using "project" for the directory itself

**Stack Path**:
The flat, one-level directory inside the **Local Git Repository** that one ComposeFlux instance reconciles. One ComposeFlux instance owns exactly one **Stack Path** and needs its own Docker host. Several instances may share a repository with different **Stack Paths**, but not a Docker host, because each removes managed **Stacks** that are absent from its own **Stack Path**.
_Avoid_: Stacks directory, root dir

**Stack Configuration**:
The optional `stack.yml` at the **Stack Path** root, defining startup order and environment variables shared by all **Stacks**.
_Avoid_: Config file

**Suspended Stack**:
A **Stack** with any active service labelled `composeflux.health.suspend=true` in Git; ComposeFlux skips deployment, health recovery, and image updates for it.
_Avoid_: Paused stack, disabled stack

**Init Service**:
A one-shot service labelled `composeflux.init=true` whose exit code `0` counts as healthy.
_Avoid_: Job, one-shot container

**Image-Update Exclusion**:
The `composeflux.image-update.exclude` label. If any service in a **Stack** sets it to `true`, the whole **Stack** is kept out of automatic image updates.

### Git

**Upstream Git Repository**:
The remote Git repository that holds the stacks and is the source of truth.
_Avoid_: Remote repo, origin

**Local Git Repository**:
The clone of the **Upstream Git Repository** at `GIT_CLONE_PATH`, owned by ComposeFlux; local changes to tracked files are discarded in favour of Git.
_Avoid_: Checkout, working copy

**Deploy Key**:
The Git credential used to reach the **Upstream Git Repository**, optionally fetched from an **External Secrets** provider.

### Reconciliation

**Reconciliation Pass**:
One execution of any ComposeFlux loop: **Git Sync**, health reconciliation, image update, or prune.
_Avoid_: Cycle, run

**Git Sync**:
The **Reconciliation Pass** that pulls the **Upstream Git Repository** and deploys the **Stacks** affected by the change.

**Force Sync**:
`composeflux sync`: a **Git Sync** that redeploys **Stacks** regardless of what changed.

**Change Impact**:
The decision, from a Git diff and a **Stack**'s dependency paths, whether the **Stack** must be deployed and whether it must be rebuilt.
_Avoid_: Drift

**Prune**:
The host-wide removal of unused Docker images, anonymous volumes, networks, and build cache; containers are not pruned.

### Secrets

**Encrypted Secrets**:
Age-encrypted dotenv files (`*.age`) committed in Git and decrypted in memory.
_Avoid_: Local secrets, offline secrets, age secrets, vault

**External Secrets**:
Secrets fetched from a provider (Bitwarden or Infisical); only one provider can be configured. A **Stack** receives them only when it sets an external secrets path label.

**External Secrets Path**:
The `composeflux.external-secrets.path` label; a comma-separated list of provider paths whose **External Secrets** are fetched for that **Stack**. A **Stack** without the label receives no **External Secrets**. Providers without a path hierarchy ignore the path values and scope by their configured project.

**Shared Secrets**:
**Encrypted Secrets** at the **Stack Path** root, applied to every **Stack**; a **Stack**'s own **Encrypted Secrets** apply only to it. **External Secrets** are fetched per **Stack**, and later sources override earlier ones: external, then root, then stack, then included directory.

### Passes

**Health Reconciliation**:
The optional **Reconciliation Pass** that checks stack health and restarts unhealthy stacks.

**Image Update**:
The optional, cron-scheduled **Reconciliation Pass** that pulls newer images and redeploys the affected **Stacks**.

**Startup Order**:
The `startup_order` list in **Stack Configuration**; listed **Stacks** deploy first, the rest in no guaranteed order.
