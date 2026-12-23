package reconcile

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/compose-spec/compose-go/v2/types"
)

// digestProject is the deterministic digest payload. Secret and config objects
// use FileObjectConfig so json.Marshal does not redact their resolved Content.
type digestProject struct {
	Services map[string]types.ServiceConfig    `json:"services"`
	Networks map[string]types.NetworkConfig    `json:"networks,omitempty"`
	Volumes  map[string]types.VolumeConfig     `json:"volumes,omitempty"`
	Secrets  map[string]types.FileObjectConfig `json:"secrets,omitempty"`
	Configs  map[string]types.FileObjectConfig `json:"configs,omitempty"`
	Models   map[string]types.ModelConfig      `json:"models,omitempty"`
}

type configReferences struct {
	networks map[string]struct{}
	volumes  map[string]struct{}
	secrets  map[string]struct{}
	configs  map[string]struct{}
	models   map[string]struct{}
}

// configDigest returns a stable SHA-256 over the rendered services of a project
// and the top-level resources they reference.
// ComposeFlux-injected labels are excluded so redeploys keep the same digest.
func configDigest(project *types.Project) (string, error) {
	if project == nil {
		return "", fmt.Errorf("project is nil")
	}
	services := make(map[string]types.ServiceConfig, len(project.Services))
	references := configReferences{
		networks: make(map[string]struct{}),
		volumes:  make(map[string]struct{}),
		secrets:  make(map[string]struct{}),
		configs:  make(map[string]struct{}),
		models:   make(map[string]struct{}),
	}
	for name, service := range project.Services {
		if len(service.Labels) > 0 {
			labels := make(types.Labels, len(service.Labels))
			for key, value := range service.Labels {
				switch key {
				case LabelManaged, LabelAppVersion, LabelDeployedAt, LabelConfigHash:
					continue
				}
				labels[key] = value
			}
			service.Labels = labels
		}
		services[name] = service
		references.addContainer(service.ContainerSpec)
		if service.Build != nil {
			for _, secret := range service.Build.Secrets {
				references.secrets[secret.Source] = struct{}{}
			}
		}
		for _, hook := range service.PreStart {
			references.addContainer(hook.ContainerSpec)
		}
	}

	secrets := referencedFileObjects(project.WorkingDir, project.Secrets, references.secrets, func(value types.SecretConfig) types.FileObjectConfig {
		return types.FileObjectConfig(value)
	})
	configs := referencedFileObjects(project.WorkingDir, project.Configs, references.configs, func(value types.ConfigObjConfig) types.FileObjectConfig {
		return types.FileObjectConfig(value)
	})
	payload := digestProject{
		Services: services,
		Networks: referencedResources(project.Networks, references.networks, func(value types.NetworkConfig) types.NetworkConfig { return value }),
		Volumes:  referencedResources(project.Volumes, references.volumes, func(value types.VolumeConfig) types.VolumeConfig { return value }),
		Secrets:  secrets,
		Configs:  configs,
		Models:   referencedResources(project.Models, references.models, func(value types.ModelConfig) types.ModelConfig { return value }),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal project: %w", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (r configReferences) addContainer(container types.ContainerSpec) {
	for name := range container.Networks {
		r.networks[name] = struct{}{}
	}
	for _, volume := range container.Volumes {
		if volume.Source != "" && (volume.Type == "" || volume.Type == types.VolumeTypeVolume) {
			r.volumes[volume.Source] = struct{}{}
		}
	}
	for _, secret := range container.Secrets {
		r.secrets[secret.Source] = struct{}{}
	}
	for _, config := range container.Configs {
		r.configs[config.Source] = struct{}{}
	}
	for name := range container.Models {
		r.models[name] = struct{}{}
	}
}

func referencedResources[T any, R any](resources map[string]T, referenced map[string]struct{}, convert func(T) R) map[string]R {
	selected := make(map[string]R, len(referenced))
	for name := range referenced {
		if resource, ok := resources[name]; ok {
			selected[name] = convert(resource)
		}
	}
	return selected
}

// referencedFileObjects includes the resolved content of referenced file-backed secrets or configs.
// When a referenced file cannot be read locally, its path remains in the digest as its identity.
func referencedFileObjects[T any](
	workingDir string,
	resources map[string]T,
	referenced map[string]struct{},
	convert func(T) types.FileObjectConfig,
) map[string]types.FileObjectConfig {
	selected := referencedResources(resources, referenced, convert)
	for name, value := range selected {
		if value.File == "" || value.Content != "" {
			continue
		}
		path := value.File
		if !filepath.IsAbs(path) {
			path = filepath.Join(workingDir, path)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		value.Content = string(content)
		selected[name] = value
	}
	return selected
}

// seedBuiltDigest refreshes the built digest from observed managed containers,
// unless a pending retry already remembers a locally built digest.
func (r *Reconciler) seedBuiltDigest(info StackInfo, project *types.Project, retryStacks map[string]retryStack) {
	if !projectBuildsImages(project) || retryStacks[project.Name].builtDigest != "" {
		return
	}
	if observed := observedConfigDigest(info, project); observed != "" {
		r.recordBuiltDigest(project.Name, observed)
	} else {
		delete(r.builtDigests, project.Name)
	}
}

// recordBuiltDigest remembers the configuration digest built for a stack.
func (r *Reconciler) recordBuiltDigest(stackName, digest string) {
	if r.builtDigests == nil {
		r.builtDigests = make(map[string]string)
	}
	r.builtDigests[stackName] = digest
}

// builtDigest returns the last configuration digest built for a stack.
func (r *Reconciler) builtDigest(stackName string) string {
	return r.builtDigests[stackName]
}
