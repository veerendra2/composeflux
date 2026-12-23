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

// loadSharedSecrets merges external secrets with stack-root encrypted secrets.
// complete is false when the external provider returned a partial snapshot.
func (r *Reconciler) loadSharedSecrets(stackRoot string) (map[string]*string, []string, bool, error) {
	sharedSecrets := make(map[string]*string)
	complete := true
	if r.extClient != nil {
		secrets, extComplete, err := r.extClient.FetchAll()
		if err != nil {
			return nil, nil, false, fmt.Errorf("failed to fetch external secrets: %w", err)
		}
		complete = extComplete
		maps.Copy(sharedSecrets, secrets)
	}
	if r.encClient == nil {
		return sharedSecrets, nil, complete, nil
	}

	encryptedSecrets, encryptedFiles, err := r.encClient.Decrypt(stackRoot)
	if err != nil {
		return nil, nil, false, fmt.Errorf("failed to decrypt root encrypted secrets in %s: %w", stackRoot, err)
	}
	maps.Copy(sharedSecrets, encryptedSecrets)
	return sharedSecrets, encryptedFiles, complete, nil
}

// loadProjectWithSecrets loads a project after applying shared, stack, and included-directory secrets.
func (r *Reconciler) loadProjectWithSecrets(ctx context.Context, repoPath string, composeCfg dockercompose.ComposeConfig, sharedSecrets map[string]*string) (loadedProject, error) {
	stackSecrets := make(map[string]*string)
	maps.Copy(stackSecrets, sharedSecrets)

	workingDir, err := resolvePathWithinRoot(repoPath, composeCfg.WorkingDir)
	if err != nil {
		return loadedProject{}, fmt.Errorf("invalid stack directory %s: %w", composeCfg.WorkingDir, err)
	}
	loaded := loadedProject{}
	directorySecrets := make(map[string]map[string]*string)
	if r.encClient != nil {
		loaded.encryptedSecretDirs = append(loaded.encryptedSecretDirs, workingDir)
		encryptedSecrets, encryptedFiles, err := r.encClient.Decrypt(workingDir)
		if err != nil {
			return loadedProject{}, fmt.Errorf("%w in %s: %w", errEncryptedSecrets, workingDir, err)
		}
		maps.Copy(stackSecrets, encryptedSecrets)
		directorySecrets[workingDir] = encryptedSecrets
		loaded.encryptedSecretFiles = append(loaded.encryptedSecretFiles, encryptedFiles...)
	}

	environmentOptions, err := cli.NewProjectOptions(composeCfg.ComposeFiles,
		cli.WithWorkingDirectory(workingDir),
		cli.WithEnv(secretEnvironment(composeCfg.Env, stackSecrets)),
		cli.WithOsEnv,
		cli.WithEnvFiles(),
		cli.WithDotEnv,
	)
	if err != nil {
		return loadedProject{}, fmt.Errorf("failed to prepare Compose environment: %w", err)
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
		encryptedSecrets, encryptedFiles, err := r.encClient.Decrypt(dir)
		if err != nil {
			return nil, fmt.Errorf("%w in %s: %w", errEncryptedSecrets, dir, err)
		}
		maps.Copy(stackSecrets, encryptedSecrets)
		directorySecrets[dir] = encryptedSecrets
		loaded.encryptedSecretFiles = append(loaded.encryptedSecretFiles, encryptedFiles...)
		return secretMapping(environment, encryptedSecrets), nil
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
