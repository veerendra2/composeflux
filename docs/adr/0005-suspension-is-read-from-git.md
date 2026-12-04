# Suspension is read from Git, not from running containers

The `composeflux.health.suspend=true` label is read from the loaded Compose project in Git. Any active service with it makes the whole **Suspended Stack** skip Git deployment (including **Force Sync**), health recovery, and image updates. Adding the label does not redeploy running containers; removing it in Git resumes management once pulled. Deleting the stack from Git still removes it, even if its old containers carry the label.

## Considered Options

- Read the label from running containers: rejected because stale labels would keep a stack suspended after Git removed the label.
