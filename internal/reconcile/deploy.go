package reconcile

import (
	"context"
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

// Deploy deploys the docker compose project with custom labels and environmental variables.
func (r *Reconciler) Deploy(ctx context.Context, project *types.Project) error {
	digest, err := configDigest(project)
	if err != nil {
		return fmt.Errorf("failed to compute stack config digest: %w", err)
	}
	if projectBuildsImages(project) {
		digest = deployedConfigDigest(digest, r.builtDigest(project.Name))
	}
	return r.deploy(ctx, project, digest)
}

// deployedConfigDigest returns the config hash label for a deployment that
// skipped Build: the last built digest only when it matches the desired digest,
// otherwise an empty digest so later Git Sync detects Drift.
func deployedConfigDigest(desired, built string) string {
	if built == desired {
		return built
	}
	return ""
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
