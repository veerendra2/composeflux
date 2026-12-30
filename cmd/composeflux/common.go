package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/veerendra2/composeflux/internal/reconcile"
	"github.com/veerendra2/composeflux/pkg/dockercompose"
	"github.com/veerendra2/composeflux/pkg/encryptedsecrets"
	"github.com/veerendra2/composeflux/pkg/externalsecrets"
	"github.com/veerendra2/composeflux/pkg/gitrepo"
	"github.com/veerendra2/gopackages/version"
)

type CommonConfig struct {
	ExternalSecrets  externalsecrets.Config  `embed:""`
	EncryptedSecrets encryptedsecrets.Config `embed:""`
	Reconciler       reconcile.Config        `embed:"" group:"Reconciler Options:"`
	Source           gitrepo.Config          `embed:"" group:"Git Source Options:"`
	DockerCompose    dockercompose.Config    `embed:"" group:"Docker Compose Options:"`
}

// removedEnvVars maps renamed environment variables to their replacements.
var removedEnvVars = []struct {
	oldName string
	newName string
}{
	{oldName: "CONFIG_FILE", newName: "STACK_CONFIG_FILE"},
	{oldName: "GIT_INTERVAL", newName: "GIT_POLL_INTERVAL"},
	{oldName: "PRUNE_INTERVAL", newName: "RESOURCE_PRUNE_INTERVAL"},
}

// Validate checks shared configuration before initializing clients.
func (c *CommonConfig) Validate() error {
	if err := rejectRemovedEnvVars(); err != nil {
		return err
	}
	if c.Source.DeployKeySecretRef != "" && !c.ExternalSecrets.Configured() {
		return fmt.Errorf("--deploy-key-secret-ref requires Bitwarden or Infisical credentials")
	}
	return c.Reconciler.Validate()
}

// rejectRemovedEnvVars fails startup when a removed variable is still set,
// preventing stale configuration from silently falling back to defaults.
func rejectRemovedEnvVars() error {
	var problems []string
	for _, v := range removedEnvVars {
		if _, ok := os.LookupEnv(v.oldName); ok {
			problems = append(problems, fmt.Sprintf("%s was removed; use %s instead", v.oldName, v.newName))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return nil
}

// InitClients initializes all required clients (secrets, git, docker, reconciler)
func (c *CommonConfig) InitClients(ctx context.Context) (*reconcile.Reconciler, func(), error) {
	externalProvider, err := c.ExternalSecrets.Provider()
	if err != nil {
		return nil, nil, err
	}
	encryptedProvider := c.EncryptedSecrets.Provider()

	extClient, err := externalsecrets.New(ctx, c.ExternalSecrets)
	if err != nil {
		slog.Error("Failed to create external secrets client", "provider", externalProvider, "error", err)
		return nil, nil, err
	}

	cleanup := func() {
		if extClient != nil {
			extClient.Close()
		}
	}

	encClient, err := encryptedsecrets.New(c.EncryptedSecrets)
	if err != nil {
		return nil, cleanup, err
	}

	if c.Source.DeployKeySecretRef != "" {
		if err := c.writeDeployKey(extClient); err != nil {
			return nil, cleanup, err
		}
	}

	// Create git client
	gClient, err := gitrepo.New(c.Source)
	if err != nil {
		slog.Error("Failed to create git client", "error", err)
		return nil, cleanup, err
	}

	// Create docker compose client
	dClient, err := newDockerClient(ctx, c.DockerCompose)
	if err != nil {
		return nil, cleanup, err
	}

	// Create reconciler
	reconciler, err := reconcile.New(c.Reconciler, encClient, extClient, gClient, dClient)
	if err != nil {
		slog.Error("Failed to create reconciler client", "error", err)
		return nil, cleanup, err
	}

	slog.Info("Reconciler configured", "stack_path", c.Reconciler.StackPath, "stack_config_file", c.Reconciler.StackConfigFile,
		"external_secrets_provider", externalProvider, "encrypted_secrets_provider", encryptedProvider, "git_poll_interval", c.Reconciler.GitPollInterval,
		"health_reconcile_interval", c.Reconciler.HealthReconcileInterval, "resource_prune_interval", c.Reconciler.ResourcePruneInterval,
		"image_update_schedule", c.Reconciler.ImageUpdateSchedule)

	return reconciler, cleanup, nil
}

// newDockerClient creates the Docker Compose client and logs the Docker version.
func newDockerClient(ctx context.Context, cfg dockercompose.Config) (dockercompose.Client, error) {
	dClient, err := dockercompose.New(cfg)
	if err != nil {
		slog.Error("Failed to create docker compose client", "error", err)
		return nil, err
	}

	versionCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	dockerVersion, err := dClient.Version(versionCtx)
	if err != nil {
		slog.Error("Failed to get docker compose version", "error", err)
		return nil, err
	}
	slog.Info("Docker version", dockerVersion...)

	return dClient, nil
}

// writeDeployKey fetches the configured SSH key and writes it with restricted permissions.
func (c *CommonConfig) writeDeployKey(client externalsecrets.Client) error {
	if client == nil {
		return fmt.Errorf("--deploy-key-secret-ref requires Bitwarden or Infisical credentials")
	}

	ref := c.Source.DeployKeySecretRef
	slog.Debug("Fetching SSH deploy key from secrets manager", "deploy_key_ref", ref)
	content, err := client.Get(ref)
	if err != nil {
		slog.Error("Failed to fetch SSH deploy key", "deploy_key_ref", ref, "error", err)
		return err
	}
	if content == "" {
		slog.Error("SSH deploy key content is empty", "deploy_key_ref", ref)
		return fmt.Errorf("SSH deploy key content is empty: %s", ref)
	}

	sshDir := filepath.Dir(c.Source.SSHKeyPath)
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		slog.Error("Failed to create ssh directory", "path", sshDir, "error", err)
		return err
	}
	_ = os.Remove(c.Source.SSHKeyPath)
	if err := os.WriteFile(c.Source.SSHKeyPath, []byte(content), 0600); err != nil {
		slog.Error("Failed to write ssh deploy key content to file", "path", c.Source.SSHKeyPath, "error", err)
		return err
	}

	slog.Info("SSH deploy key written", "deploy_key_ref", ref, "path", c.Source.SSHKeyPath)
	return nil
}

// logVersionInfo logs the version information and build context.
func logVersionInfo() {
	slog.Info("Version information", version.Info()...)
	slog.Debug("Build context", version.BuildContext()...)
}

// newSignalContext returns a context that is canceled on OS interrupt signals.
func newSignalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// Setup performs shared startup: logs version info, sets up signal handling,
// and initializes all clients. Returns the reconciler, a context bound to
// OS signals, and a cleanup function that cancels the context and closes clients.
func (c *CommonConfig) Setup() (*reconcile.Reconciler, context.Context, func(), error) {
	logVersionInfo()

	ctx, stop := newSignalContext()

	rClient, clientCleanup, err := c.InitClients(ctx)
	if err != nil {
		stop()
		if clientCleanup != nil {
			clientCleanup()
		}
		return nil, nil, nil, err
	}

	cleanup := func() {
		stop()
		clientCleanup()
	}

	return rClient, ctx, cleanup, nil
}
