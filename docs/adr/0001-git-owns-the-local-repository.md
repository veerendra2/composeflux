# Git owns the local Git repository

Git is the source of truth. Before the startup checkout and before each upstream reset, ComposeFlux discards local changes to tracked files and warns with their paths. Untracked files are preserved. Changed tracked paths are reset explicitly, then a normal checkout or `MergeReset` moves to the target revision.

## Considered Options

- `git clean` or go-git `HardReset`/forced checkout: rejected because they delete unrelated untracked files.
- Stash, commit, or merge application-written changes: rejected because containers writing through bind mounts would silently diverge from Git.

## Consequences

Mutable application data must live outside tracked files. Containers that write to tracked files through bind mounts lose those changes on the next sync.
