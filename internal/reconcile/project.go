package reconcile

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"

	"github.com/compose-spec/compose-go/v2/cli"
	"github.com/compose-spec/compose-go/v2/types"

	"github.com/veerendra2/composeflux/pkg/dockercompose"
)

var errEncryptedSecrets = errors.New("encrypted secrets failure")

type loadedProject struct {
	project              *types.Project
	sources              composeSources
	encryptedSecretFiles []string
	encryptedSecretDirs  []string
}

// loadRootEncryptedSecrets decrypts encrypted secrets at the stack root.
func (r *Reconciler) loadRootEncryptedSecrets(stackRoot string) (map[string]*string, []string, error) {
	rootSecrets := make(map[string]*string)
	if r.encClient == nil {
		return rootSecrets, nil, nil
	}

	encryptedSecrets, encryptedFiles, err := r.encClient.Decrypt(stackRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decrypt root encrypted secrets in %s: %w", stackRoot, err)
	}
	maps.Copy(rootSecrets, encryptedSecrets)
	return rootSecrets, encryptedFiles, nil
}

// loadProjectWithSecrets loads a project after applying stack external, shared, stack, and included-directory secrets.
func (r *Reconciler) loadProjectWithSecrets(ctx context.Context, repoPath string, composeCfg dockercompose.ComposeConfig, rootSecrets map[string]*string) (loadedProject, error) {
	encryptedSecrets := make(map[string]*string)
	maps.Copy(encryptedSecrets, rootSecrets)
	stackSecrets := make(map[string]*string)
	maps.Copy(stackSecrets, encryptedSecrets)

	workingDir, err := resolvePathWithinRoot(repoPath, composeCfg.WorkingDir)
	if err != nil {
		return loadedProject{}, fmt.Errorf("invalid stack directory %s: %w", composeCfg.WorkingDir, err)
	}
	loaded := loadedProject{}
	directorySecrets := make(map[string]map[string]*string)
	if r.encClient != nil {
		loaded.encryptedSecretDirs = append(loaded.encryptedSecretDirs, workingDir)
		encrypted, encryptedFiles, err := r.encClient.Decrypt(workingDir)
		if err != nil {
			return loadedProject{}, fmt.Errorf("%w in %s: %w", errEncryptedSecrets, workingDir, err)
		}
		maps.Copy(encryptedSecrets, encrypted)
		maps.Copy(stackSecrets, encrypted)
		directorySecrets[workingDir] = encrypted
		loaded.encryptedSecretFiles = append(loaded.encryptedSecretFiles, encryptedFiles...)
	}

	loadDirectorySecrets := func(dir string, environment types.Mapping) (types.Mapping, error) {
		dir, err := resolvePathWithinRoot(repoPath, dir)
		if err != nil {
			return nil, err
		}
		if r.encClient == nil {
			return environment, nil
		}
		if secrets, seen := directorySecrets[dir]; seen {
			return secretMapping(environment, secrets), nil
		}
		loaded.encryptedSecretDirs = append(loaded.encryptedSecretDirs, dir)
		secrets, encryptedFiles, err := r.encClient.Decrypt(dir)
		if err != nil {
			return nil, fmt.Errorf("%w in %s: %w", errEncryptedSecrets, dir, err)
		}
		maps.Copy(encryptedSecrets, secrets)
		maps.Copy(stackSecrets, secrets)
		directorySecrets[dir] = secrets
		loaded.encryptedSecretFiles = append(loaded.encryptedSecretFiles, encryptedFiles...)
		return secretMapping(environment, secrets), nil
	}

	newEnvironmentOptions := func(secrets map[string]*string) (*cli.ProjectOptions, error) {
		options, err := cli.NewProjectOptions(composeCfg.ComposeFiles,
			cli.WithWorkingDirectory(workingDir),
			cli.WithEnv(secretEnvironment(composeCfg.Env, secrets)),
			cli.WithOsEnv,
			cli.WithEnvFiles(),
			cli.WithDotEnv,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to prepare Compose environment: %w", err)
		}
		return options, nil
	}

	if r.extClient != nil {
		options, err := newEnvironmentOptions(encryptedSecrets)
		if err != nil {
			return loadedProject{}, err
		}
		paths, err := discoverExternalSecretPaths(ctx, repoPath, composeCfg.ComposeFiles, workingDir, options.Environment, loadDirectorySecrets)
		if err != nil {
			return loadedProject{}, err
		}
		if len(paths) > 0 {
			externalSecrets, err := r.extClient.FetchPaths(paths)
			if err != nil {
				return loadedProject{}, fmt.Errorf("failed to fetch external secrets: %w", err)
			}
			stackSecrets = make(map[string]*string)
			maps.Copy(stackSecrets, externalSecrets)
			maps.Copy(stackSecrets, encryptedSecrets)
		}
	}

	environmentOptions, err := newEnvironmentOptions(stackSecrets)
	if err != nil {
		return loadedProject{}, err
	}

	loaded.sources, err = collectComposeSources(ctx, repoPath, composeCfg.ComposeFiles, workingDir, environmentOptions.Environment, loadDirectorySecrets)
	if err != nil {
		return loadedProject{}, err
	}

	composeCfg.Env = secretEnvironment(composeCfg.Env, stackSecrets)
	loaded.project, err = r.dClient.LoadProject(ctx, composeCfg)
	if err != nil {
		return loadedProject{}, err
	}
	if expectedName := filepath.Base(composeCfg.WorkingDir); loaded.project.Name != expectedName {
		return loadedProject{}, fmt.Errorf("compose project name %q must match stack directory %q", loaded.project.Name, expectedName)
	}
	loaded.project.ComposeFiles = loaded.sources.composeFiles
	return loaded, nil
}

func hasProjectLabel(project *types.Project, label string) bool {
	for _, service := range project.Services {
		if service.Labels[label] == ValueTrue {
			return true
		}
	}
	return false
}

// secretMapping overlays non-nil secret values on a Compose environment.
func secretMapping(environment types.Mapping, secrets map[string]*string) types.Mapping {
	environment = environment.Clone()
	for key, value := range secrets {
		if value != nil {
			environment[key] = *value
		}
	}
	return environment
}

// secretEnvironment appends non-nil secret values to a Compose environment list.
func secretEnvironment(base []string, secrets map[string]*string) []string {
	environment := append([]string(nil), base...)
	for key, value := range secrets {
		if value != nil {
			environment = append(environment, fmt.Sprintf("%s=%s", key, *value))
		}
	}
	return environment
}
