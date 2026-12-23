package reconcile

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// UpdateImages checks all discovered stacks for Docker image updates and redeploys any that have new images.
func (r *Reconciler) UpdateImages(ctx context.Context) error {
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	repoPath, stackRoot, err := r.sourceRoots()
	if err != nil {
		return err
	}
	globalEnvs, _, _, err := r.loadStackConfig(stackRoot)
	if err != nil {
		return err
	}

	composeCfgs, err := discoverComposeStacks(stackRoot, globalEnvs)
	if err != nil {
		return err
	}

	sharedSecrets, _, _, err := r.loadSharedSecrets(stackRoot)
	if err != nil {
		return err
	}

	var (
		stackStates  StackStateMap
		statesLoaded bool
		statesErr    error
	)
	for _, composeCfg := range composeCfgs {
		loaded, err := r.loadProjectWithSecrets(ctx, repoPath, composeCfg, sharedSecrets)
		if err != nil {
			if errors.Is(err, errEncryptedSecrets) {
				return err
			}
			slog.Warn("Failed to load stack, skipping", "stack_path", composeCfg.WorkingDir, "error", err)
			continue
		}

		if hasProjectLabel(loaded.project, LabelSuspend) {
			slog.Debug("Stack is suspended, skipping image updates", "stack_name", loaded.project.Name)
			continue
		}
		if hasProjectLabel(loaded.project, LabelImageUpdateExclude) {
			slog.Debug("Stack has image update excluded, skipping", "stack_name", loaded.project.Name)
			continue
		}

		hasUpdate, err := r.dClient.HasImageUpdates(ctx, loaded.project)
		if err != nil {
			slog.Warn("Failed to check image updates", "stack_name", loaded.project.Name, "error", err)
			continue
		}

		if !hasUpdate {
			slog.Debug("All images up to date", "stack_name", loaded.project.Name)
			continue
		}

		if err := r.dClient.Pull(ctx, loaded.project); err != nil {
			slog.Warn("Failed to pull updated images, skipping redeploy", "stack_name", loaded.project.Name, "error", err)
			continue
		}

		if projectBuildsImages(loaded.project) {
			if !statesLoaded {
				stackStates, statesErr = r.getStackStates(ctx)
				statesLoaded = true
				if statesErr != nil {
					slog.Warn("Failed to get stack states, skipping built digest refresh", "error", statesErr)
				}
			}
			if statesErr == nil {
				r.seedBuiltDigest(stackStates[loaded.project.Name], loaded.project, r.pendingRetryStacks())
			}
		}

		start := time.Now()
		if err := r.Deploy(ctx, loaded.project); err != nil {
			slog.Warn("Failed to redeploy stack after image update", "stack_name", loaded.project.Name, "error", err)
			continue
		}

		r.healthFailCounts[loaded.project.Name] = 0
		slog.Info("Deployed stack", "stack_name", loaded.project.Name, "reason", "image_update",
			"duration", time.Since(start).Round(time.Second))
	}

	return nil
}
