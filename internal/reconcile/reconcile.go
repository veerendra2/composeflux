package reconcile

import (
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/veerendra2/composeflux/pkg/dockercompose"
	"github.com/veerendra2/composeflux/pkg/encryptedsecrets"
	"github.com/veerendra2/composeflux/pkg/externalsecrets"
	"github.com/veerendra2/composeflux/pkg/gitrepo"
)

type Config struct {
	StackPath               string        `name:"stack-path" help:"Path to compose stack directory in git repository" env:"STACK_PATH" required:"" group:"Reconciler Options:"`
	StackConfigFile         string        `name:"stack-config-file" help:"Stack configuration file name" env:"STACK_CONFIG_FILE" default:"stack.yml" group:"Reconciler Options:"`
	GitPollInterval         time.Duration `name:"git-poll-interval" help:"Git repository polling interval" env:"GIT_POLL_INTERVAL" default:"5m" group:"Reconciler Options:"`
	HealthReconcileInterval time.Duration `name:"health-reconcile-interval" help:"Interval for proactive stack health reconciliation. Set to 0 to disable." env:"HEALTH_RECONCILE_INTERVAL" default:"0" group:"Reconciler Options:"`
	ImageUpdateSchedule     string        `name:"image-update-schedule" help:"Cron expression for Docker image update checks, e.g. '0 3 * * 1'. Empty = disabled." env:"IMAGE_UPDATE_SCHEDULE" default:"" group:"Reconciler Options:"`
	ResourcePruneInterval   time.Duration `name:"resource-prune-interval" help:"Interval for periodic Docker resource pruning (images, volumes, networks, build cache). Set to 0 to disable." env:"RESOURCE_PRUNE_INTERVAL" default:"24h" group:"Reconciler Options:"`
}

func (c Config) Validate() error {
	if c.GitPollInterval <= 0 {
		return fmt.Errorf("--git-poll-interval must be greater than zero")
	}
	if c.HealthReconcileInterval < 0 {
		return fmt.Errorf("--health-reconcile-interval must not be negative")
	}
	if c.ResourcePruneInterval < 0 {
		return fmt.Errorf("--resource-prune-interval must not be negative")
	}
	if c.ImageUpdateSchedule != "" {
		if _, err := cron.ParseStandard(c.ImageUpdateSchedule); err != nil {
			return fmt.Errorf("invalid --image-update-schedule: %w", err)
		}
	}
	if err := validateRelativePath("--stack-path", "repository root", c.StackPath); err != nil {
		return err
	}
	if err := validateRelativePath("--stack-config-file", "stack path", c.StackConfigFile); err != nil {
		return err
	}
	return nil
}

// validateRelativePath rejects absolute or escaping configuration paths before clients initialize.
func validateRelativePath(flag, rootDescription, value string) error {
	if filepath.IsAbs(value) {
		return fmt.Errorf("%s must be a relative path", flag)
	}
	if !pathWithinRoot(".", filepath.Clean(value)) {
		return fmt.Errorf("%s must not escape the %s", flag, rootDescription)
	}
	return nil
}

type Reconciler struct {
	stackConfigFile string
	stackPath       string

	gitPollInterval         time.Duration
	healthReconcileInterval time.Duration
	imageUpdateSchedule     string
	resourcePruneInterval   time.Duration

	encClient encryptedsecrets.Client
	extClient externalsecrets.Client
	gClient   gitrepo.Client
	dClient   dockercompose.Client

	reconcileMu      sync.Mutex
	healthFailCounts map[string]int
	pendingGitSync   *pendingGitSync
	builtDigests     map[string]string
}

// New creates a reconciler from its configuration and integration clients.
func New(cfg Config, lClient encryptedsecrets.Client, rClient externalsecrets.Client, gClient gitrepo.Client, dClient dockercompose.Client) (*Reconciler, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Reconciler{
		stackConfigFile: cfg.StackConfigFile,
		stackPath:       cfg.StackPath,

		gitPollInterval:         cfg.GitPollInterval,
		healthReconcileInterval: cfg.HealthReconcileInterval,
		imageUpdateSchedule:     cfg.ImageUpdateSchedule,
		resourcePruneInterval:   cfg.ResourcePruneInterval,

		encClient: lClient,
		extClient: rClient,
		gClient:   gClient,
		dClient:   dClient,

		healthFailCounts: make(map[string]int),
		builtDigests:     make(map[string]string),
	}, nil
}
