package externalsecrets

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	openbao "github.com/openbao/openbao/api/v2"
)

const (
	defaultOpenBaoAddr                = "http://127.0.0.1:8200"
	defaultOpenBaoAuthMethod          = "token"
	defaultOpenBaoMountPath           = "secret"
	defaultOpenBaoKubernetesTokenPath = "/var/run/secrets/kubernetes.io/serviceaccount/token"

	openBaoAuthToken      = "token"
	openBaoAuthAppRole    = "approle"
	openBaoAuthKubernetes = "kubernetes"

	openBaoRequestTimeout  = 30 * time.Second
	openBaoReloginInterval = 30 * time.Second
)

type OpenBaoConfig struct {
	Addr                string `name:"addr" help:"OpenBao server address" env:"ADDR" default:"http://127.0.0.1:8200"`
	AuthMethod          string `name:"auth-method" help:"Authentication method: token, approle, or kubernetes" env:"AUTH_METHOD" default:"token"`
	Token               string `name:"token" help:"Token (token auth)" env:"TOKEN" xor:"external-provider"`
	RoleID              string `name:"role-id" help:"Role ID (AppRole auth)" env:"ROLE_ID"`
	SecretID            string `name:"secret-id" help:"Secret ID (AppRole auth)" env:"SECRET_ID"`
	KubernetesRole      string `name:"kubernetes-role" help:"Role name (Kubernetes auth)" env:"KUBERNETES_ROLE"`
	KubernetesTokenPath string `name:"kubernetes-token-path" help:"Service account token path (Kubernetes auth)" env:"KUBERNETES_TOKEN_PATH" default:"/var/run/secrets/kubernetes.io/serviceaccount/token"`
	MountPath           string `name:"mount-path" help:"KV v2 secrets engine mount path" env:"MOUNT_PATH" default:"secret"`
	SecretPath          string `name:"secret-path" help:"Secret path in the KV v2 engine (comma-separated for multiple paths)" env:"SECRET_PATH"`
	CACert              string `name:"ca-cert" help:"Path to a PEM CA certificate for the OpenBao server" env:"CA_CERT"`
}

// configured reports whether any OpenBao-specific configuration was supplied.
func (c OpenBaoConfig) configured() bool {
	return c.Token != "" || c.RoleID != "" || c.SecretID != "" || c.KubernetesRole != "" ||
		c.SecretPath != "" || c.CACert != "" ||
		(c.Addr != "" && c.Addr != defaultOpenBaoAddr) ||
		(c.AuthMethod != "" && c.AuthMethod != defaultOpenBaoAuthMethod) ||
		(c.MountPath != "" && c.MountPath != defaultOpenBaoMountPath) ||
		(c.KubernetesTokenPath != "" && c.KubernetesTokenPath != defaultOpenBaoKubernetesTokenPath)
}

// normalized applies defaults and trims path-like settings.
func (c OpenBaoConfig) normalized() OpenBaoConfig {
	if c.Addr == "" {
		c.Addr = defaultOpenBaoAddr
	}
	if c.AuthMethod == "" {
		c.AuthMethod = defaultOpenBaoAuthMethod
	}
	c.AuthMethod = strings.ToLower(strings.TrimSpace(c.AuthMethod))
	if c.MountPath == "" {
		c.MountPath = defaultOpenBaoMountPath
	}
	c.MountPath = strings.Trim(strings.TrimSpace(c.MountPath), "/")
	if c.KubernetesTokenPath == "" {
		c.KubernetesTokenPath = defaultOpenBaoKubernetesTokenPath
	}
	return c
}

// validate checks that the OpenBao credentials, auth method, and paths are configured.
func (c OpenBaoConfig) validate() error {
	c = c.normalized()
	switch c.AuthMethod {
	case openBaoAuthToken:
		if c.Token == "" {
			return fmt.Errorf("openbao provider with token auth requires: --openbao-token")
		}
	case openBaoAuthAppRole:
		if c.RoleID == "" || c.SecretID == "" {
			return fmt.Errorf("openbao provider with approle auth requires: --openbao-role-id, --openbao-secret-id")
		}
	case openBaoAuthKubernetes:
		if c.KubernetesRole == "" {
			return fmt.Errorf("openbao provider with kubernetes auth requires: --openbao-kubernetes-role")
		}
	default:
		return fmt.Errorf("unsupported openbao auth method %q: must be token, approle, or kubernetes", c.AuthMethod)
	}
	if len(parseOpenBaoSecretPaths(c.SecretPath)) == 0 {
		return fmt.Errorf("openbao provider requires: --openbao-secret-path")
	}
	if c.MountPath == "" {
		return fmt.Errorf("openbao provider mount path must not be empty")
	}
	return nil
}

type openBaoClient struct {
	client      *openbao.Client
	mountPath   string
	secretPaths []string

	cancel context.CancelFunc
	done   chan struct{}
}

type openBaoLoginFunc func(context.Context) (*openbao.Secret, error)

// FetchAll retrieves all secrets from the configured KV v2 paths.
func (c *openBaoClient) FetchAll() (map[string]*string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), openBaoRequestTimeout)
	defer cancel()

	kv := c.client.KVv2(c.mountPath)
	result := make(map[string]*string)
	var hasSuccess bool

	for _, path := range c.secretPaths {
		secret, err := kv.Get(ctx, path)
		if err != nil {
			slog.Warn("Failed to fetch secrets from path", "path", path, "error", err)
			continue
		}

		hasSuccess = true
		slog.Debug("Fetched secrets from path", "path", path, "count", len(secret.Data))
		for key, raw := range secret.Data {
			value, ok := openBaoScalarString(raw)
			if !ok {
				slog.Warn("Skipped non-scalar secret value", "path", path, "key", key)
				continue
			}
			result[key] = &value
		}
	}

	if !hasSuccess {
		return nil, fmt.Errorf("failed to fetch secrets from all configured paths")
	}

	return result, nil
}

// Get retrieves a secret value by key from the first configured path that contains it.
func (c *openBaoClient) Get(key string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), openBaoRequestTimeout)
	defer cancel()

	kv := c.client.KVv2(c.mountPath)
	for _, path := range c.secretPaths {
		secret, err := kv.Get(ctx, path)
		if err != nil {
			continue
		}
		raw, ok := secret.Data[key]
		if !ok {
			continue
		}
		value, ok := openBaoScalarString(raw)
		if !ok {
			return "", fmt.Errorf("secret %q in path %q is not a scalar value", key, path)
		}
		return value, nil
	}

	return "", fmt.Errorf("secret %q not found in any configured path", key)
}

// Close stops token renewal; the OpenBao API client requires no explicit cleanup.
func (c *openBaoClient) Close() {
	if c.cancel != nil {
		c.cancel()
	}
	if c.done != nil {
		<-c.done
	}
}

// startRenewal renews the login token in the background and logs in again when renewal ends.
func (c *openBaoClient) startRenewal(ctx context.Context, secret *openbao.Secret, login openBaoLoginFunc) {
	if secret == nil || secret.Auth == nil || secret.Auth.LeaseDuration <= 0 {
		return
	}
	renewCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.done = make(chan struct{})
	go func() {
		defer close(c.done)
		c.renew(renewCtx, secret, login)
	}()
}

func (c *openBaoClient) renew(ctx context.Context, secret *openbao.Secret, login openBaoLoginFunc) {
	for {
		watcher, err := c.client.NewLifetimeWatcher(&openbao.LifetimeWatcherInput{Secret: secret})
		if err != nil {
			slog.Warn("Failed to start OpenBao token renewal", "error", err)
			return
		}
		go watcher.Start()

		select {
		case <-ctx.Done():
			watcher.Stop()
			return
		case err := <-watcher.DoneCh():
			if err != nil {
				slog.Warn("OpenBao token renewal stopped", "error", err)
			}
		}
		watcher.Stop()

		for {
			if ctx.Err() != nil {
				return
			}
			secret, err = login(ctx)
			if err == nil {
				break
			}
			slog.Warn("Failed to re-authenticate with OpenBao", "error", err)
			timer := time.NewTimer(openBaoReloginInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

type appRoleAuth struct {
	roleID   string
	secretID string
}

func (a appRoleAuth) Login(ctx context.Context, client *openbao.Client) (*openbao.Secret, error) {
	return client.Logical().WriteWithContext(ctx, "auth/approle/login", map[string]any{
		"role_id":   a.roleID,
		"secret_id": a.secretID,
	})
}

type kubernetesAuth struct {
	role      string
	tokenPath string
}

func (a kubernetesAuth) Login(ctx context.Context, client *openbao.Client) (*openbao.Secret, error) {
	token, err := os.ReadFile(a.tokenPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read Kubernetes service account token at %s: %w", a.tokenPath, err)
	}
	jwt := strings.TrimSpace(string(token))
	if jwt == "" {
		return nil, fmt.Errorf("kubernetes service account token at %s is empty", a.tokenPath)
	}
	return client.Logical().WriteWithContext(ctx, "auth/kubernetes/login", map[string]any{
		"role": a.role,
		"jwt":  jwt,
	})
}

// NewOpenBaoClient authenticates and returns a client for the configured OpenBao KV v2 paths.
func NewOpenBaoClient(ctx context.Context, cfg OpenBaoConfig) (Client, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	cfg = cfg.normalized()

	apiCfg := openbao.NewConfig()
	if apiCfg.Error != nil {
		return nil, apiCfg.Error
	}
	apiCfg.Address = cfg.Addr
	if cfg.CACert != "" {
		if err := apiCfg.ConfigureTLS(&openbao.TLSConfig{CACert: cfg.CACert}); err != nil {
			return nil, fmt.Errorf("failed to configure OpenBao TLS: %w", err)
		}
	}
	apiClient, err := openbao.NewClient(apiCfg)
	if err != nil {
		return nil, err
	}

	client := &openBaoClient{
		client:      apiClient,
		mountPath:   cfg.MountPath,
		secretPaths: parseOpenBaoSecretPaths(cfg.SecretPath),
	}

	switch cfg.AuthMethod {
	case openBaoAuthToken:
		apiClient.SetToken(cfg.Token)
		if _, err := apiClient.Auth().Token().LookupSelfWithContext(ctx); err != nil {
			return nil, fmt.Errorf("failed to authenticate to OpenBao: %w", err)
		}
	case openBaoAuthAppRole:
		login := func(ctx context.Context) (*openbao.Secret, error) {
			return apiClient.Auth().Login(ctx, appRoleAuth{roleID: cfg.RoleID, secretID: cfg.SecretID})
		}
		secret, err := login(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to authenticate to OpenBao: %w", err)
		}
		client.startRenewal(ctx, secret, login)
	case openBaoAuthKubernetes:
		login := func(ctx context.Context) (*openbao.Secret, error) {
			return apiClient.Auth().Login(ctx, kubernetesAuth{role: cfg.KubernetesRole, tokenPath: cfg.KubernetesTokenPath})
		}
		secret, err := login(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to authenticate to OpenBao: %w", err)
		}
		client.startRenewal(ctx, secret, login)
	}

	return client, nil
}

// parseOpenBaoSecretPaths normalizes a comma-separated list of KV v2 secret paths.
func parseOpenBaoSecretPaths(value string) []string {
	var paths []string
	for path := range strings.SplitSeq(value, ",") {
		if path = strings.Trim(strings.TrimSpace(path), "/"); path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

// openBaoScalarString converts a KV value to an environment value. Nested maps and lists are rejected.
func openBaoScalarString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case bool:
		return strconv.FormatBool(v), true
	case json.Number:
		return v.String(), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		return "", false
	}
}
