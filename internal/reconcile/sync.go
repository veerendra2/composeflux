// Sync changes from upstream Git repository and deploy updated/new stacks.
package reconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/veerendra2/composeflux/pkg/dockercompose"
	"github.com/veerendra2/composeflux/pkg/gitrepo"
)

type loadedStack struct {
	project     *types.Project
	digest      string
	build       bool
	reason      string
	builtDigest string
}

type retryStack struct {
	rebuild     bool
	builtDigest string
}

type pendingGitSync struct {
	changes     map[string]gitrepo.ChangeAction
	force       bool
	retryStacks map[string]retryStack
}

type syncState struct {
	repoPath          string
	configFile        string
	currentStacks     StackStateMap
	changedPaths      map[string]gitrepo.ChangeAction
	force             bool
	sharedSecrets     map[string]*string
	sharedSecretFiles []string
	sharedSecretDir   string
	secretsComplete   bool
	retryStacks       map[string]retryStack
}

// GitSync pulls changes from the Git repository and deploys stacks which are changed or new.
// If force is true, all non-suspended stacks are deployed regardless of git diff.
func (r *Reconciler) GitSync(ctx context.Context, force bool) error {
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()

	if r.pendingGitSync == nil {
		r.pendingGitSync = &pendingGitSync{changes: make(map[string]gitrepo.ChangeAction), force: force}
	} else {
		r.pendingGitSync.force = r.pendingGitSync.force || force
		slog.Debug("Retrying pending Git reconciliation", "changed_files", len(r.pendingGitSync.changes), "force", r.pendingGitSync.force)
	}
	pending := r.pendingGitSync
	changedFiles, err := r.gClient.Pull(ctx)
	if err != nil {
		return err
	}
	for _, change := range changedFiles {
		pending.changes[change.Path] = change.Action
	}

	repoPath, stackRoot, err := r.sourceRoots()
	if err != nil {
		r.pendingGitSync = nil
		return err
	}
	changedPaths := absoluteChanges(repoPath, pending.changes)

	globalEnv, startupOrder, configFile, err := r.loadStackConfig(stackRoot)
	if err != nil {
		r.pendingGitSync = nil
		return err
	}
	composeCfgs, err := discoverComposeStacks(stackRoot, globalEnv)
	if err != nil {
		r.pendingGitSync = nil
		return err
	}
	warnMissingStartupOrder(stackRoot, startupOrder)

	currentStacks, err := r.getStackStates(ctx)
	if err != nil {
		return err
	}
	sharedSecrets, sharedSecretFiles, secretsComplete, err := r.loadSharedSecrets(stackRoot)
	if err != nil {
		return err
	}
	var sharedSecretDir string
	if r.encClient != nil {
		sharedSecretDir = stackRoot
	}

	toDeploy, loadFailures, err := r.selectStacks(ctx, composeCfgs, syncState{
		repoPath:          repoPath,
		configFile:        configFile,
		currentStacks:     currentStacks,
		changedPaths:      changedPaths,
		force:             pending.force,
		sharedSecrets:     sharedSecrets,
		sharedSecretFiles: sharedSecretFiles,
		sharedSecretDir:   sharedSecretDir,
		secretsComplete:   secretsComplete,
		retryStacks:       pending.retryStacks,
	})
	if err != nil {
		slog.Warn("Stack selection aborted, no deployments attempted", "load_failed", loadFailures, "error", err)
		return err
	}
	failedStacks, err := r.deployStacks(ctx, toDeploy, deploymentOrder(toDeploy, startupOrder))
	// Per-stack "Deployed stack" lines already report success.
	level := slog.LevelDebug
	if loadFailures > 0 || len(failedStacks) > 0 {
		level = slog.LevelWarn
	}
	slog.Log(ctx, level, "Stack deployment summary",
		"deployed", len(toDeploy)-len(failedStacks),
		"deploy_failed", len(failedStacks),
		"load_failed", loadFailures,
		"skipped", len(composeCfgs)-len(toDeploy)-loadFailures,
	)
	clear(pending.changes)
	pending.force = false
	pending.retryStacks = failedStacks
	if err != nil {
		return err
	}

	if err := r.PruneStacks(ctx, composeCfgs); err != nil {
		return fmt.Errorf("failed to prune stacks: %w", err)
	}
	clear(r.healthFailCounts)
	r.pendingGitSync = nil
	return nil
}

// hasPendingGitSync reports whether a pulled change set still requires successful reconciliation.
func (r *Reconciler) hasPendingGitSync() bool {
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()
	return r.pendingGitSync != nil
}

// pendingRetryStacks returns retries remembered from the previous failed Git Sync.
func (r *Reconciler) pendingRetryStacks() map[string]retryStack {
	if r.pendingGitSync == nil {
		return nil
	}
	return r.pendingGitSync.retryStacks
}

// selectStacks loads each source stack and selects those requiring deployment or rebuilding.
func (r *Reconciler) selectStacks(
	ctx context.Context,
	composeCfgs []dockercompose.ComposeConfig,
	state syncState,
) (map[string]loadedStack, int, error) {
	selected := make(map[string]loadedStack)
	loadFailures := 0
	for _, composeCfg := range composeCfgs {
		loaded, err := r.loadProjectWithSecrets(ctx, state.repoPath, composeCfg, state.sharedSecrets)
		if err != nil {
			loadFailures++
			if errors.Is(err, errEncryptedSecrets) {
				return nil, loadFailures, err
			}
			slog.Warn("Failed to load stack, skipping", "stack_path", composeCfg.WorkingDir, "error", err)
			continue
		}

		if hasProjectLabel(loaded.project, LabelSuspend) {
			slog.Debug("Skipping suspended stack", "stack_name", loaded.project.Name)
			continue
		}

		secretDirs := append([]string(nil), loaded.encryptedSecretDirs...)
		if state.sharedSecretDir != "" {
			secretDirs = append(secretDirs, state.sharedSecretDir)
		}
		extraFiles := append(loaded.encryptedSecretFiles, state.sharedSecretFiles...)
		extraFiles = append(extraFiles, loaded.sources.dependencyFiles...)
		extraFiles = append(extraFiles, loaded.sources.envFiles...)
		extraFiles = append(extraFiles, state.configFile)
		dependencies := buildStackDependencies(state.repoPath, loaded.project, extraFiles, loaded.sources.dependencyFiles, secretDirs, loaded.sources.optionalFiles)
		if r.encClient != nil {
			dependencies.isEncryptedSecret = r.encClient.IsSecretFile
		}

		digest, err := configDigest(loaded.project)
		if err != nil {
			loadFailures++
			slog.Warn("Failed to compute stack config digest, skipping", "stack_name", loaded.project.Name, "error", err)
			continue
		}

		stackInfo, exists := state.currentStacks[loaded.project.Name]
		buildsImages := projectBuildsImages(loaded.project)
		r.seedBuiltDigest(stackInfo, loaded.project, state.retryStacks)
		drifted := exists && stackInfo.Healthy && state.secretsComplete && stackDrifted(stackInfo, loaded.project, digest)
		if drifted {
			slog.Debug("Stack configuration drift detected", "stack_name", loaded.project.Name)
		} else if !state.secretsComplete && exists && stackInfo.Healthy {
			slog.Debug("External secret snapshot incomplete, skipping Drift detection", "stack_name", loaded.project.Name)
		}
		retryState, retry := state.retryStacks[loaded.project.Name]
		retryBuild := retryState.rebuild
		if retry && retryState.builtDigest != "" && buildsImages && digest != retryState.builtDigest {
			retryBuild = true
		}
		impact := decideChangeImpact(stackState{
			exists:       exists,
			healthy:      stackInfo.Healthy,
			retry:        retry,
			retryBuild:   retryBuild,
			force:        state.force,
			drifted:      drifted,
			buildsImages: buildsImages,
		}, state.changedPaths, dependencies)
		switch impact.reason {
		case reasonRetry:
			slog.Debug("Retrying failed stack", "stack_name", loaded.project.Name, "rebuild", retryBuild)
		case reasonForce:
			slog.Debug("Stack selected by force sync", "stack_name", loaded.project.Name)
		}
		for _, match := range impact.matches {
			path := match.path
			if relativePath, err := filepath.Rel(state.repoPath, path); err == nil {
				path = filepath.ToSlash(relativePath)
			}
			slog.Debug("Git change affects stack",
				"stack_name", loaded.project.Name,
				"action", string(match.action),
				"path", path,
				"reason", match.reason,
				"rebuild", match.rebuild,
			)
		}
		if impact.deploy {
			selected[loaded.project.Name] = loadedStack{
				project:     loaded.project,
				digest:      digest,
				build:       impact.build,
				reason:      impact.reason,
				builtDigest: retryState.builtDigest,
			}
		}
	}
	return selected, loadFailures, nil
}

// deployStacks builds and deploys selected stacks, returning failed stacks for targeted retries.
func (r *Reconciler) deployStacks(ctx context.Context, stacks map[string]loadedStack, order []string) (map[string]retryStack, error) {
	failedStacks := make(map[string]retryStack)
	var deployErrors []error
	for _, name := range order {
		stack := stacks[name]
		start := time.Now()
		buildsImages := projectBuildsImages(stack.project)
		builtDigest := stack.builtDigest
		if builtDigest == "" {
			builtDigest = r.builtDigest(name)
		}
		if stack.build {
			if err := r.dClient.Build(ctx, stack.project); err != nil {
				slog.Warn("Failed to build stack image, skipping deploy", "stack_name", name, "error", err)
				failedStacks[name] = retryStack{rebuild: true, builtDigest: builtDigest}
				deployErrors = append(deployErrors, fmt.Errorf("failed to build stack %s: %w", name, err))
				continue
			}
			if buildsImages {
				r.recordBuiltDigest(name, stack.digest)
				builtDigest = stack.digest
			}
		}
		deployDigest := stack.digest
		if buildsImages && !stack.build {
			deployDigest = deployedConfigDigest(stack.digest, builtDigest)
		}
		if err := r.deploy(ctx, stack.project, deployDigest); err != nil {
			slog.Warn("Failed to deploy stack", "stack_name", name, "error", err)
			failedStacks[name] = retryStack{rebuild: false, builtDigest: builtDigest}
			deployErrors = append(deployErrors, fmt.Errorf("failed to deploy stack %s: %w", name, err))
			continue
		}
		slog.Info("Deployed stack", "stack_name", name, "reason", stack.reason,
			"duration", time.Since(start).Round(time.Second))
	}
	return failedStacks, errors.Join(deployErrors...)
}

// deploymentOrder places configured startup-order stacks before all remaining selections.
func deploymentOrder(stacks map[string]loadedStack, startupOrder []string) []string {
	order := make([]string, 0, len(stacks))
	added := make(map[string]struct{}, len(stacks))
	for _, name := range startupOrder {
		if _, exists := stacks[name]; exists {
			order = append(order, name)
			added[name] = struct{}{}
		}
	}
	for name := range stacks {
		if _, exists := added[name]; !exists {
			order = append(order, name)
		}
	}
	return order
}

// absoluteChanges converts repository-relative Git change paths into absolute paths.
func absoluteChanges(root string, changes map[string]gitrepo.ChangeAction) map[string]gitrepo.ChangeAction {
	absolute := make(map[string]gitrepo.ChangeAction, len(changes))
	for path, action := range changes {
		absolute[filepath.Clean(filepath.Join(root, path))] = action
	}
	return absolute
}

// warnMissingStartupOrder reports configured startup entries without source directories.
func warnMissingStartupOrder(stackRoot string, startupOrder []string) {
	for _, stackName := range startupOrder {
		path := filepath.Clean(filepath.Join(stackRoot, stackName))
		if !pathWithinRoot(stackRoot, path) {
			slog.Warn("Stack directory in startup_order is outside stack root", "startup_order_item", stackName)
			continue
		}
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			slog.Warn("Stack directory in startup_order not found", "startup_order_item", stackName, "expected_path", path)
		}
	}
}
