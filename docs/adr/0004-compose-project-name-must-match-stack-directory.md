# Compose project name must match the stack directory

A loaded **Compose project** whose name differs from its **Stack** directory name is rejected before it is built or deployed. Custom `name:` values are not supported. Stack discovery, deployment, and removal after a Git deletion all key on the directory name, so a differing project name would orphan containers.

## Considered Options

- Rename the project automatically: rejected because it hides a configuration mistake.
- Support custom names: rejected because removal of a deleted stack cannot find a project by a name that is no longer in Git.
