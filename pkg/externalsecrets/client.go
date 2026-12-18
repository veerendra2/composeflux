package externalsecrets

import (
	"context"
	"fmt"
	"strings"
)

type Config struct {
	Bitwarden BitwardenConfig `embed:"" prefix:"bitwarden-" envprefix:"BITWARDEN_" group:"Bitwarden Options:"`
	Infisical InfisicalConfig `embed:"" prefix:"infisical-" envprefix:"INFISICAL_" group:"Infisical Options:"`
	OpenBao   OpenBaoConfig   `embed:"" prefix:"openbao-" envprefix:"OPENBAO_" group:"OpenBao Options:"`
}

type Client interface {
	// FetchAll retrieves all secrets from the remote provider.
	FetchAll() (map[string]*string, error)
	// Get retrieves one secret by key or ID.
	Get(id string) (string, error)
	Close()
}

// Configured reports whether any external secrets provider configuration is present.
func (c Config) Configured() bool {
	return c.Bitwarden.configured() || c.Infisical.configured() || c.OpenBao.configured()
}

// Provider returns and validates the configured external secrets provider.
func (c Config) Provider() (string, error) {
	var providers []string
	if c.Bitwarden.configured() {
		providers = append(providers, "bitwarden")
	}
	if c.Infisical.configured() {
		providers = append(providers, "infisical")
	}
	if c.OpenBao.configured() {
		providers = append(providers, "openbao")
	}

	if len(providers) > 1 {
		return "", fmt.Errorf("multiple external secrets providers configured: %s", strings.Join(providers, ", "))
	}
	if len(providers) == 0 {
		return "", nil
	}

	switch providers[0] {
	case "bitwarden":
		if err := c.Bitwarden.validate(); err != nil {
			return "", err
		}
	case "infisical":
		if err := c.Infisical.validate(); err != nil {
			return "", err
		}
	case "openbao":
		if err := c.OpenBao.validate(); err != nil {
			return "", err
		}
	}
	return providers[0], nil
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
	case "openbao":
		return NewOpenBaoClient(ctx, cfg.OpenBao)
	default:
		return nil, fmt.Errorf("unsupported external secrets provider: %s", provider)
	}
}
