package reconcile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v4"
)

type stackConfig struct {
	StartupOrder []string          `yaml:"startup_order"`
	Envs         map[string]string `yaml:"envs"`
}

// load reads and parses a stack configuration file.
func load(path string) (*stackConfig, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg stackConfig
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// sourceRoots returns canonical repository and stack roots after containment validation.
func (r *Reconciler) sourceRoots() (string, string, error) {
	repoPath, err := resolvePathWithinRoot(r.gClient.Path(), r.gClient.Path())
	if err != nil {
		return "", "", fmt.Errorf("invalid repository path: %w", err)
	}
	stackPath, err := resolvePathWithinRoot(repoPath, filepath.Join(repoPath, r.stackPath))
	if err != nil {
		return "", "", fmt.Errorf("invalid stack path: %w", err)
	}
	return repoPath, stackPath, nil
}

// stackConfigPath resolves the configured path beneath the stack root.
func (r *Reconciler) stackConfigPath(stackRoot string) (string, error) {
	path, err := filepath.Abs(filepath.Clean(filepath.Join(stackRoot, r.stackConfigFile)))
	if err != nil {
		return "", err
	}
	if !pathWithinRoot(stackRoot, path) {
		return "", fmt.Errorf("config path %s is outside stack root %s", path, stackRoot)
	}
	parent, err := resolvePathWithinRoot(stackRoot, filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("invalid config directory: %w", err)
	}
	path = filepath.Join(parent, filepath.Base(path))
	if _, err = os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return path, nil
	} else if err != nil {
		return "", err
	}
	return resolvePathWithinRoot(stackRoot, path)
}

// loadStackConfig loads stack.yml and returns its path for dependency tracking.
func (r *Reconciler) loadStackConfig(stackRoot string) ([]string, []string, string, error) {
	var envs []string
	var startupOrder []string

	configPath, err := r.stackConfigPath(stackRoot)
	if err != nil {
		return nil, nil, "", err
	}
	cfg, err := load(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, configPath, nil
		}
		return nil, nil, "", fmt.Errorf("failed to load stack config %s: %w", configPath, err)
	}
	for key, value := range cfg.Envs {
		envs = append(envs, fmt.Sprintf("%s=%s", key, value))
	}
	startupOrder = cfg.StartupOrder

	return envs, startupOrder, configPath, nil
}
