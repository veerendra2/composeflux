# Use the Compose SDK, with our own include walker for change detection

Compose Go loads and resolves each Compose model, and go-git handles Git operations. ComposeFlux keeps one minimal recursive walker over `include` and `extends` sources, because the SDK does not expose the full nested source graph that **Change Impact** needs. The walker validates that files stay inside the repository, memoizes visited files, and keeps known-but-missing files tracked so deletions show up in Git diffs.

## Considered Options

- Rely only on the SDK's loaded project: rejected because `extends.file` sources are dropped after merging and nested includes are not listed.
- Add service objects or new packages around dependency analysis: rejected to keep the project structure small.
