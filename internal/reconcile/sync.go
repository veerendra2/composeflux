// Sync changes from upstream Git repository and deploy updated/new stacks.
package reconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/veerendra2/composeflux/pkg/dockercompose"
	"github.com/veerendra2/composeflux/pkg/gitrepo"
)

type loadedStack struct {
	project *types.Project
	build   bool
	reason  string
}

type pendingGitSync struct {
	changes     map[string]gitrepo.ChangeAction
	force       bool
	retryStacks map[string]bool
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
	retryStacks       map[string]bool
}

type stackSkip struct {
	name   string
	reason string
}

// SyncOptions configures a one-shot Sync.
type SyncOptions struct {
	// Force reconciles every non-suspended stack regardless of drift.
	Force bool
}

// SyncResult summarizes a one-shot Sync.
type SyncResult struct {
	Deployed   int
	Failed     int
	LoadFailed int
	Skipped    int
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

	state, composeCfgs, startupOrder, err := r.prepareSync(ctx, pending.changes, pending.force, pending.retryStacks)
	if err != nil {
		return err
	}

	toDeploy, skipped, loadFailures, err := r.selectStacks(ctx, composeCfgs, state)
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
		"skipped", len(skipped),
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

// Sync performs a standalone one-shot reconciliation of the stack path. It pulls the
// Upstream Git Repository, deploys stacks with drift (new, changed, or unhealthy), or every
// non-suspended stack when Force is set, removes managed stacks deleted from Git, and returns a
// summary. It keeps no pending state for a later retry; the returned error reports any stack load,
// build, deployment, or prune failure.
func (r *Reconciler) Sync(ctx context.Context, opts SyncOptions) (SyncResult, error) {
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()

	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}

	changedFiles, err := r.gClient.Pull(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	changes := make(map[string]gitrepo.ChangeAction, len(changedFiles))
	for _, change := range changedFiles {
		changes[change.Path] = change.Action
	}

	state, composeCfgs, startupOrder, err := r.prepareSync(ctx, changes, opts.Force, nil)
	if err != nil {
		return SyncResult{}, err
	}

	toDeploy, skipped, loadFailures, err := r.selectStacks(ctx, composeCfgs, state)
	if err != nil {
		slog.Warn("Stack selection aborted, no deployments attempted", "load_failed", loadFailures, "error", err)
		return SyncResult{LoadFailed: loadFailures}, err
	}
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].name < skipped[j].name })
	for _, skip := range skipped {
		slog.Info("Skipped stack", "stack_name", skip.name, "reason", skip.reason)
	}

	failedStacks, deployErr := r.deployStacks(ctx, toDeploy, deploymentOrder(toDeploy, startupOrder))
	result := SyncResult{
		Deployed:   len(toDeploy) - len(failedStacks),
		Failed:     len(failedStacks),
		LoadFailed: loadFailures,
		Skipped:    len(skipped),
	}
	level := slog.LevelInfo
	if result.Failed > 0 || result.LoadFailed > 0 {
		level = slog.LevelWarn
	}
	slog.Log(ctx, level, "Sync summary",
		"deployed", result.Deployed,
		"deploy_failed", result.Failed,
		"load_failed", result.LoadFailed,
		"skipped", result.Skipped,
	)

	var syncErrors []error
	if loadFailures > 0 {
		syncErrors = append(syncErrors, fmt.Errorf("%d stack(s) failed to load", loadFailures))
	}
	if deployErr != nil {
		syncErrors = append(syncErrors, deployErr)
	}
	if err := r.PruneStacks(ctx, composeCfgs); err != nil {
		syncErrors = append(syncErrors, fmt.Errorf("failed to prune stacks: %w", err))
	}
	return result, errors.Join(syncErrors...)
}

// prepareSync loads the Git changes, stack configuration, current Docker state, and shared
// secrets shared by GitSync and Sync.
func (r *Reconciler) prepareSync(ctx context.Context, changes map[string]gitrepo.ChangeAction, force bool, retryStacks map[string]bool) (syncState, []dockercompose.ComposeConfig, []string, error) {
	repoPath, stackRoot, err := r.sourceRoots()
	if err != nil {
		return syncState{}, nil, nil, err
	}
	changedPaths := absoluteChanges(repoPath, changes)

	globalEnv, startupOrder, configFile, err := r.loadStackConfig(stackRoot)
	if err != nil {
		return syncState{}, nil, nil, err
	}
	composeCfgs, err := discoverComposeStacks(stackRoot, globalEnv)
	if err != nil {
		return syncState{}, nil, nil, err
	}
	warnMissingStartupOrder(stackRoot, startupOrder)

	currentStacks, err := r.getStackStates(ctx)
	if err != nil {
		return syncState{}, nil, nil, err
	}
	sharedSecrets, sharedSecretFiles, err := r.loadSharedSecrets(stackRoot)
	if err != nil {
		return syncState{}, nil, nil, err
	}
	var sharedSecretDir string
	if r.encClient != nil {
		sharedSecretDir = stackRoot
	}

	return syncState{
		repoPath:          repoPath,
		configFile:        configFile,
		currentStacks:     currentStacks,
		changedPaths:      changedPaths,
		force:             force,
		sharedSecrets:     sharedSecrets,
		sharedSecretFiles: sharedSecretFiles,
		sharedSecretDir:   sharedSecretDir,
		retryStacks:       retryStacks,
	}, composeCfgs, startupOrder, nil
}

// hasPendingGitSync reports whether a pulled change set still requires successful reconciliation.
func (r *Reconciler) hasPendingGitSync() bool {
	r.reconcileMu.Lock()
	defer r.reconcileMu.Unlock()
	return r.pendingGitSync != nil
}

// selectStacks loads each source stack and selects those requiring deployment or rebuilding.
// It also returns the stacks that were skipped and why.
func (r *Reconciler) selectStacks(
	ctx context.Context,
	composeCfgs []dockercompose.ComposeConfig,
	state syncState,
) (map[string]loadedStack, []stackSkip, int, error) {
	selected := make(map[string]loadedStack)
	var skipped []stackSkip
	loadFailures := 0
	for _, composeCfg := range composeCfgs {
		loaded, err := r.loadProjectWithSecrets(ctx, state.repoPath, composeCfg, state.sharedSecrets)
		if err != nil {
			loadFailures++
			if errors.Is(err, errEncryptedSecrets) {
				return nil, nil, loadFailures, err
			}
			slog.Warn("Failed to load stack, skipping", "stack_path", composeCfg.WorkingDir, "error", err)
			continue
		}

		if hasProjectLabel(loaded.project, LabelSuspend) {
			slog.Debug("Skipping suspended stack", "stack_name", loaded.project.Name)
			skipped = append(skipped, stackSkip{name: loaded.project.Name, reason: "suspended"})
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

		stackInfo, exists := state.currentStacks[loaded.project.Name]

		retryBuild, retry := state.retryStacks[loaded.project.Name]
		impact := changeImpact{}
		reason := "changed"
		switch {
		case retry:
			slog.Debug("Retrying failed stack", "stack_name", loaded.project.Name, "rebuild", retryBuild)
			impact = changeImpact{deploy: true, build: retryBuild || state.force}
			reason = "retry"
		case !exists:
			impact = changeImpact{deploy: true, build: true}
			reason = "new"
		case !stackInfo.Healthy:
			impact = changeImpact{deploy: true, build: true}
			reason = "unhealthy"
		case state.force:
			slog.Debug("Stack selected by force sync", "stack_name", loaded.project.Name)
			impact = changeImpact{deploy: true, build: true}
			reason = "force"
		}
		if len(state.changedPaths) > 0 && (retry || !impact.deploy) {
			changedImpact := dependencies.impact(state.changedPaths)
			if changedImpact.deploy {
				for _, match := range changedImpact.matches {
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
				impact.deploy = true
				impact.build = impact.build || changedImpact.build
			}
		}
		if impact.deploy {
			selected[loaded.project.Name] = loadedStack{project: loaded.project, build: impact.build, reason: reason}
		} else {
			skipped = append(skipped, stackSkip{name: loaded.project.Name, reason: "up_to_date"})
		}
	}
	return selected, skipped, loadFailures, nil
}

// deployStacks builds and deploys selected stacks, returning failed stacks for targeted retries.
func (r *Reconciler) deployStacks(ctx context.Context, stacks map[string]loadedStack, order []string) (map[string]bool, error) {
	failedStacks := make(map[string]bool)
	var deployErrors []error
	for _, name := range order {
		stack := stacks[name]
		start := time.Now()
		if stack.build {
			if err := r.dClient.Build(ctx, stack.project); err != nil {
				slog.Warn("Failed to build stack image, skipping deploy", "stack_name", name, "error", err)
				failedStacks[name] = true
				deployErrors = append(deployErrors, fmt.Errorf("failed to build stack %s: %w", name, err))
				continue
			}
		}
		if err := r.Deploy(ctx, stack.project); err != nil {
			slog.Warn("Failed to deploy stack", "stack_name", name, "error", err)
			failedStacks[name] = false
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
