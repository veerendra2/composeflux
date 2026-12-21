package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

// configDigest returns a stable SHA-256 over the rendered services of a project.
// ComposeFlux-injected labels are excluded so redeploys keep the same digest.
func configDigest(project *types.Project) (string, error) {
	if project == nil {
		return "", fmt.Errorf("project is nil")
	}
	services := make(map[string]types.ServiceConfig, len(project.Services))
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
	}
	data, err := json.Marshal(services)
	if err != nil {
		return "", fmt.Errorf("failed to marshal services: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// Deploy deploys the docker compose project with custom labels and environmental variables.
func (r *Reconciler) Deploy(ctx context.Context, project *types.Project) error {
	digest, err := configDigest(project)
	if err != nil {
		return fmt.Errorf("failed to compute stack config digest: %w", err)
	}
	return r.deploy(ctx, project, digest)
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
