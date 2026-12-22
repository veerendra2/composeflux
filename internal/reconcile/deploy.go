package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/veerendra2/gopackages/version"
)

const (
	LabelAppVersion         = "composeflux.version"
	LabelDeployedAt         = "composeflux.deployed-at"
	LabelManaged            = "composeflux.managed"
	LabelConfigHash         = "composeflux.config-hash"
	LabelImageUpdateExclude = "composeflux.image-update.exclude"
	LabelSuspend            = "composeflux.health.suspend"
	LabelInit               = "composeflux.init"
	ValueTrue               = "true"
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

	secrets, err := referencedFileObjects(project.WorkingDir, project.Secrets, references.secrets, func(value types.SecretConfig) types.FileObjectConfig {
		return types.FileObjectConfig(value)
	}, "secret")
	if err != nil {
		return "", err
	}
	configs, err := referencedFileObjects(project.WorkingDir, project.Configs, references.configs, func(value types.ConfigObjConfig) types.FileObjectConfig {
		return types.FileObjectConfig(value)
	}, "config")
	if err != nil {
		return "", err
	}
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
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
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
	if len(referenced) == 0 {
		return nil
	}
	selected := make(map[string]R, len(referenced))
	for name := range referenced {
		if resource, ok := resources[name]; ok {
			selected[name] = convert(resource)
		}
	}
	if len(selected) == 0 {
		return nil
	}
	return selected
}

// referencedFileObjects includes the resolved content of referenced file-backed secrets or configs.
func referencedFileObjects[T any](
	workingDir string,
	resources map[string]T,
	referenced map[string]struct{},
	convert func(T) types.FileObjectConfig,
	kind string,
) (map[string]types.FileObjectConfig, error) {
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
			return nil, fmt.Errorf("failed to read referenced %s file %s: %w", kind, path, err)
		}
		value.Content = string(content)
		selected[name] = value
	}
	return selected, nil
}

// Deploy deploys the docker compose project with custom labels and environmental variables.
func (r *Reconciler) Deploy(ctx context.Context, project *types.Project) error {
	digest, err := configDigest(project)
	if err != nil {
		return fmt.Errorf("failed to compute stack config digest: %w", err)
	}
	if projectBuildsImages(project) {
		digest = r.builtDigest(project.Name)
	}
	return r.deploy(ctx, project, digest)
}

// seedBuiltDigest records the observed container digest when no built digest is known yet.
func (r *Reconciler) seedBuiltDigest(info StackInfo, project *types.Project) {
	if !projectBuildsImages(project) || r.builtDigest(project.Name) != "" {
		return
	}
	if observed := observedConfigDigest(info, project); observed != "" {
		r.recordBuiltDigest(project.Name, observed)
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

// deploy injects labels using a precomputed config digest and deploys the project.
func (r *Reconciler) deploy(ctx context.Context, project *types.Project, digest string) error {
	deployedAt := time.Now().Format(time.RFC3339)

	// Add composeflux management labels
	for serviceName, svc := range project.Services {
		if svc.Labels == nil {
			svc.Labels = make(types.Labels)
		}

		svc.Labels[LabelManaged] = ValueTrue
		svc.Labels[LabelAppVersion] = version.Version
		svc.Labels[LabelDeployedAt] = deployedAt
		svc.Labels[LabelConfigHash] = digest

		project.Services[serviceName] = svc
	}

	return r.dClient.Up(ctx, project)
}
