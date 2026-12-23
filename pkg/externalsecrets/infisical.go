package externalsecrets

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	infisical "github.com/infisical/go-sdk"
)

const (
	defaultInfisicalSiteURL    = "https://app.infisical.com"
	defaultInfisicalSecretPath = "/"
)

type InfisicalConfig struct {
	SiteUrl      string `name:"site-url" help:"Site URL" env:"SITE_URL" default:"https://app.infisical.com"`
	ClientID     string `name:"client-id" help:"Client ID (Universal Auth)" env:"CLIENT_ID" and:"infisical" xor:"external-provider"`
	ClientSecret string `name:"client-secret" help:"Client Secret (Universal Auth)" env:"CLIENT_SECRET" and:"infisical"`
	Environment  string `name:"environment" help:"Environment slug" env:"ENVIRONMENT" and:"infisical"`
	ProjectID    string `name:"project-id" help:"Project ID" env:"PROJECT_ID" and:"infisical"`
	SecretPath   string `name:"secret-path" help:"Secret path (comma-separated for multiple paths)" env:"SECRET_PATH" default:"/"`
}

// configured reports whether any Infisical-specific configuration was supplied.
func (c InfisicalConfig) configured() bool {
	return c.ClientID != "" || c.ClientSecret != "" || c.Environment != "" || c.ProjectID != "" ||
		(c.SiteUrl != "" && c.SiteUrl != defaultInfisicalSiteURL) ||
		(c.SecretPath != "" && c.SecretPath != defaultInfisicalSecretPath)
}

// validate checks that all required Infisical credentials are configured.
func (c InfisicalConfig) validate() error {
	if c.ClientID == "" || c.ClientSecret == "" || c.Environment == "" || c.ProjectID == "" {
		return fmt.Errorf("infisical provider requires: --infisical-client-id, " +
			"--infisical-client-secret, --infisical-environment, --infisical-project-id")
	}
	return nil
}

type infisicalClient struct {
	projectID   string
	environment string
	secretPaths []string

	infClient infisical.InfisicalClientInterface
}

// Get retrieves a secret value by secret key.
func (c *infisicalClient) Get(key string) (string, error) {
	for _, path := range c.secretPaths {
		secret, err := c.infClient.Secrets().Retrieve(infisical.RetrieveSecretOptions{
			SecretKey:   key,
			Environment: c.environment,
			ProjectID:   c.projectID,
			SecretPath:  path,
		})
		if err == nil {
			return secret.SecretValue, nil
		}
	}

	return "", fmt.Errorf("secret %q not found in any configured path", key)
}

// FetchAll retrieves all secrets. complete is false when any path fails while another succeeds.
func (c *infisicalClient) FetchAll() (map[string]*string, bool, error) {
	result := make(map[string]*string)
	var hasSuccess, hasFailure bool

	for _, path := range c.secretPaths {
		listResult, err := c.infClient.Secrets().ListSecrets(infisical.ListSecretsOptions{
			Environment: c.environment,
			ProjectID:   c.projectID,
			SecretPath:  path,
		})
		if err != nil {
			hasFailure = true
			slog.Warn("Failed to fetch secrets from path", "path", path, "error", err)
			continue
		}

		hasSuccess = true
		slog.Debug("Fetched secrets from path", "path", path, "count", len(listResult.Secrets))
		for _, secret := range listResult.Secrets {
			value := secret.SecretValue
			result[secret.SecretKey] = &value
		}
	}

	if !hasSuccess {
		return nil, false, fmt.Errorf("failed to fetch secrets from all configured paths")
	}

	return result, !hasFailure, nil
}

// Close releases provider resources; the Infisical SDK requires no explicit cleanup.
func (c *infisicalClient) Close() {
}

// NewInfisicalClient authenticates and returns a client for the configured secret paths.
func NewInfisicalClient(ctx context.Context, cfg InfisicalConfig) (Client, error) {
	if cfg.SiteUrl == "" {
		cfg.SiteUrl = defaultInfisicalSiteURL
	}
	if cfg.SecretPath == "" {
		cfg.SecretPath = defaultInfisicalSecretPath
	}
	autoTokenRefresh := true
	client := infisical.NewInfisicalClient(ctx, infisical.Config{
		SiteUrl:          cfg.SiteUrl,
		AutoTokenRefresh: &autoTokenRefresh,
	})
	if _, err := client.Auth().UniversalAuthLogin(cfg.ClientID, cfg.ClientSecret); err != nil {
		return nil, err
	}

	secretPaths := parseSecretPaths(cfg.SecretPath)
	if len(secretPaths) == 0 {
		return nil, fmt.Errorf("no secret paths provided in INFISICAL_SECRET_PATH")
	}

	return &infisicalClient{
		projectID:   cfg.ProjectID,
		environment: cfg.Environment,
		secretPaths: secretPaths,
		infClient:   client,
	}, nil
}

// parseSecretPaths normalizes a comma-separated list of Infisical paths.
func parseSecretPaths(value string) []string {
	var paths []string
	for path := range strings.SplitSeq(value, ",") {
		if path = strings.TrimSpace(path); path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}
