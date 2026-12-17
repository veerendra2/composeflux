package externalsecrets

import (
	"context"
	"fmt"
	"strings"
)

type Config struct {
	Bitwarden BitwardenConfig `embed:"" prefix:"bitwarden-" envprefix:"BITWARDEN_" group:"Bitwarden Options:"`
	Infisical InfisicalConfig `embed:"" prefix:"infisical-" envprefix:"INFISICAL_" group:"Infisical Options:"`
}

type Client interface {
	// FetchPaths retrieves secrets from the given provider paths.
	// Providers without a path hierarchy ignore the paths and fetch their configured scope.
	FetchPaths(paths []string) (map[string]*string, error)
	// Get retrieves one secret by key or ID.
	Get(id string) (string, error)
	Close()
}

// ParseSecretPaths normalizes a comma-separated list of provider paths.
func ParseSecretPaths(value string) []string {
	var paths []string
	for path := range strings.SplitSeq(value, ",") {
		if path = strings.TrimSpace(path); path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

// Configured reports whether any external secrets provider configuration is present.
func (c Config) Configured() bool {
	return c.Bitwarden.configured() || c.Infisical.configured()
}

// Provider returns and validates the configured external secrets provider.
func (c Config) Provider() (string, error) {
	bitwardenConfigured := c.Bitwarden.configured()
	infisicalConfigured := c.Infisical.configured()

	if bitwardenConfigured && infisicalConfigured {
		return "", fmt.Errorf("multiple external secrets providers configured: bitwarden and infisical")
	}
	if bitwardenConfigured {
		if err := c.Bitwarden.validate(); err != nil {
			return "", err
		}
		return "bitwarden", nil
	}
	if infisicalConfigured {
		if err := c.Infisical.validate(); err != nil {
			return "", err
		}
		return "infisical", nil
	}
	return "", nil
}

// New creates an external secrets client based on the configured provider.
// It returns nil, nil when no provider is configured.
func New(ctx context.Context, cfg Config) (Client, error) {
	provider, err := cfg.Provider()
	if err != nil {
		return nil, err
	}

	switch provider {
	case "":
		return nil, nil
	case "bitwarden":
		return NewBitwardenClient(cfg.Bitwarden)
	case "infisical":
		return NewInfisicalClient(ctx, cfg.Infisical)
	default:
		return nil, fmt.Errorf("unsupported external secrets provider: %s", provider)
	}
}
