package reconcile

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/veerendra2/composeflux/pkg/gitrepo"
)

type dependencyPaths struct {
	filePaths     []string
	bindPaths     []string
	buildContexts []string
	dockerfiles   map[string]struct{}
	optionalFiles map[string]struct{}
}

type stackDependencies struct {
	filePaths           []string
	directoryPaths      []string
	buildContexts       []string
	rebuildFiles        map[string]struct{}
	dockerfiles         map[string]struct{}
	encryptedSecretDirs map[string]struct{}
	isEncryptedSecret   func(string) bool
}

type changeImpact struct {
	deploy  bool
	build   bool
	reason  string
	matches []changeMatch
}

type changeMatch struct {
	path    string
	action  gitrepo.ChangeAction
	reason  string
	rebuild bool
}

// resolvePathWithinRoot resolves symlinks and rejects paths outside root.
func resolvePathWithinRoot(root, path string) (string, error) {
	_, resolved, err := resolvePathsWithinRoot(root, path)
	return resolved, err
}

// resolvePathsWithinRoot returns Git-visible and canonical paths confined to root.
func resolvePathsWithinRoot(root, path string) (string, string, error) {
	root, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", err
	}
	path, err = filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", "", err
	}
	if !pathWithinRoot(root, path) {
		return "", "", fmt.Errorf("path %s is outside repository %s", path, root)
	}
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", err
	}
	if !pathWithinRoot(resolvedRoot, resolvedPath) {
		return "", "", fmt.Errorf("path %s resolves outside repository %s", path, resolvedRoot)
	}
	return path, resolvedPath, nil
}

// projectDependencyPaths extracts file, bind, and build-context references from a loaded project.
func projectDependencyPaths(project *types.Project) dependencyPaths {
	if project == nil {
		return dependencyPaths{}
	}

	filePaths := make(map[string]struct{})
	bindPaths := make(map[string]struct{})
	buildContexts := make(map[string]struct{})
	dockerfiles := make(map[string]struct{})
	optionalFiles := make(map[string]struct{})
	addPath := func(paths map[string]struct{}, path string) string {
		if path == "" {
			return ""
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(project.WorkingDir, path)
		}
		path = filepath.Clean(path)
		paths[path] = struct{}{}
		return path
	}

	defaultEnvFile := filepath.Join(project.WorkingDir, ".env")
	addPath(filePaths, defaultEnvFile)
	optionalFiles[filepath.Clean(defaultEnvFile)] = struct{}{}
	for _, path := range project.ComposeFiles {
		addPath(filePaths, path)
	}
	for _, config := range project.Configs {
		addPath(filePaths, config.File)
	}
	for _, secret := range project.Secrets {
		addPath(filePaths, secret.File)
	}
	for _, service := range project.Services {
		for _, envFile := range service.EnvFiles {
			path := addPath(filePaths, envFile.Path)
			if !envFile.Required && path != "" {
				optionalFiles[path] = struct{}{}
			}
		}
		for _, volume := range service.Volumes {
			if volume.Type == types.VolumeTypeBind {
				addPath(bindPaths, volume.Source)
			}
		}
		if service.Extends != nil {
			addPath(filePaths, service.Extends.File)
		}
		if service.Build != nil {
			addPath(buildContexts, service.Build.Context)
			if service.Build.DockerfileInline != "" {
				continue
			}
			dockerfile := service.Build.Dockerfile
			if dockerfile == "" {
				dockerfile = "Dockerfile"
			}
			if filepath.IsAbs(dockerfile) {
				dockerfiles[filepath.Clean(dockerfile)] = struct{}{}
				addPath(filePaths, dockerfile)
			} else {
				dockerfile = filepath.Join(service.Build.Context, dockerfile)
				dockerfiles[filepath.Clean(addPath(filePaths, dockerfile))] = struct{}{}
			}
		}
	}

	return dependencyPaths{
		filePaths:     slices.Collect(maps.Keys(filePaths)),
		bindPaths:     slices.Collect(maps.Keys(bindPaths)),
		buildContexts: slices.Collect(maps.Keys(buildContexts)),
		dockerfiles:   dockerfiles,
		optionalFiles: optionalFiles,
	}
}

// projectBuildsImages reports whether any service builds an image.
func projectBuildsImages(project *types.Project) bool {
	if project == nil {
		return false
	}
	for _, service := range project.Services {
		if service.Build != nil {
			return true
		}
	}
	return false
}

// buildStackDependencies validates and classifies project dependencies used for Git matching.
func buildStackDependencies(repoPath string, project *types.Project, extraFiles, composeFiles, encryptedSecretDirs []string, optionalFiles map[string]struct{}) stackDependencies {
	paths := projectDependencyPaths(project)
	paths.filePaths = append(paths.filePaths, extraFiles...)
	maps.Copy(paths.optionalFiles, optionalFiles)
	dependencies := stackDependencies{
		dockerfiles:         make(map[string]struct{}),
		rebuildFiles:        make(map[string]struct{}),
		encryptedSecretDirs: make(map[string]struct{}, len(encryptedSecretDirs)),
	}

	for _, dir := range encryptedSecretDirs {
		dependencies.encryptedSecretDirs[filepath.Clean(dir)] = struct{}{}
	}
	for dockerfile := range paths.dockerfiles {
		dependencies.dockerfiles[dockerfile] = struct{}{}
	}
	// Compose sources can change build arguments, including ones removed before load.
	if projectBuildsImages(project) {
		for _, path := range composeFiles {
			if pathWithinRoot(repoPath, path) {
				dependencies.rebuildFiles[filepath.Clean(path)] = struct{}{}
			}
		}
	}

	defaultEnvPath := filepath.Join(project.WorkingDir, ".env")
	seenFiles := make(map[string]struct{}, len(paths.filePaths))
	for _, path := range paths.filePaths {
		if _, ok := seenFiles[path]; ok {
			continue
		}
		seenFiles[path] = struct{}{}
		if !pathWithinRoot(repoPath, path) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			_, optional := paths.optionalFiles[path]
			if errors.Is(err, os.ErrNotExist) && path != defaultEnvPath && !optional {
				slog.Warn("Dependency path does not exist", "stack_name", project.Name, "path", path)
			}
			dependencies.filePaths = append(dependencies.filePaths, path)
			continue
		}
		if info.IsDir() {
			dependencies.directoryPaths = append(dependencies.directoryPaths, path)
		} else {
			dependencies.filePaths = append(dependencies.filePaths, path)
		}
	}
	for _, path := range paths.bindPaths {
		if !pathWithinRoot(repoPath, path) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				slog.Warn("Dependency path does not exist", "stack_name", project.Name, "path", path)
				// Before the pull, a missing bind source may have been a file or a directory.
				dependencies.directoryPaths = append(dependencies.directoryPaths, path)
			}
			continue
		}
		if info.IsDir() {
			dependencies.directoryPaths = append(dependencies.directoryPaths, path)
		} else {
			dependencies.filePaths = append(dependencies.filePaths, path)
		}
	}

	for _, contextDir := range paths.buildContexts {
		if !pathWithinRoot(repoPath, contextDir) {
			continue
		}
		if _, err := os.Stat(contextDir); errors.Is(err, os.ErrNotExist) {
			slog.Warn("Build context directory does not exist", "stack_name", project.Name, "path", contextDir)
		}
		dependencies.buildContexts = append(dependencies.buildContexts, contextDir)
	}

	return dependencies
}

// impact determines whether changed paths require deployment and image rebuilding.
func (d stackDependencies) impact(changedPaths map[string]gitrepo.ChangeAction) changeImpact {
	impact := changeImpact{}
	for _, changedPath := range slices.Sorted(maps.Keys(changedPaths)) {
		match := changeMatch{path: changedPath, action: changedPaths[changedPath]}
		if d.isEncryptedSecret != nil && d.isEncryptedSecret(changedPath) {
			secretDir := filepath.Dir(changedPath)
			if resolvedDir, err := filepath.EvalSymlinks(secretDir); err == nil {
				secretDir = filepath.Clean(resolvedDir)
			}
			if _, ok := d.encryptedSecretDirs[secretDir]; ok {
				match.reason = "encrypted_secret"
			}
		}

		for _, filePath := range d.filePaths {
			if changedPath == filePath {
				if _, ok := d.dockerfiles[filePath]; ok {
					match.reason = "dockerfile"
					match.rebuild = true
				} else if _, ok := d.rebuildFiles[filePath]; ok {
					match.reason = "compose_build_source"
					match.rebuild = true
				} else if match.reason == "" {
					match.reason = "dependency_file"
				}
				break
			}
		}
		for _, directoryPath := range d.directoryPaths {
			if pathContains(directoryPath, changedPath) {
				if match.reason == "" {
					match.reason = "dependency_directory"
				}
				break
			}
		}
		for _, contextDir := range d.buildContexts {
			if pathContains(contextDir, changedPath) {
				match.rebuild = true
				if match.reason == "" || match.reason == "dependency_directory" {
					match.reason = "build_context"
				}
				break
			}
		}
		if match.reason != "" {
			impact.deploy = true
			impact.build = impact.build || match.rebuild
			impact.matches = append(impact.matches, match)
		}
	}
	return impact
}

// pathWithinRoot reports whether a path is lexically contained by a root directory.
func pathWithinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// pathContains reports whether a path is equal to or nested beneath a directory.
func pathContains(dir, path string) bool {
	if path == dir {
		return true
	}
	return strings.HasPrefix(path, dir+string(filepath.Separator))
}
