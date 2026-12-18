package externalsecrets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func writeOpenBaoJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeOpenBaoError(w http.ResponseWriter, status int, message string) {
	errs := []string{}
	if message != "" {
		errs = append(errs, message)
	}
	writeOpenBaoJSON(w, status, map[string]any{"errors": errs})
}

func openBaoKVPayload(data map[string]any) map[string]any {
	return map[string]any{
		"request_id": "test",
		"data": map[string]any{
			"data": data,
			"metadata": map[string]any{
				"created_time":  "2026-01-01T00:00:00Z",
				"deletion_time": "",
				"destroyed":     false,
				"version":       1,
			},
		},
	}
}

func openBaoAuthPayload(token string) map[string]any {
	return map[string]any{
		"request_id": "test",
		"auth": map[string]any{
			"client_token":   token,
			"lease_duration": 3600,
			"renewable":      true,
			"policies":       []string{"default"},
		},
	}
}

type fakeOpenBaoPath struct {
	status  int
	data    map[string]any
	message string
}

// newFakeOpenBaoServer serves token auth, token renewal, and KV v2 reads for one mount path.
func newFakeOpenBaoServer(mount, token string, paths map[string]fakeOpenBaoPath) *httptest.Server {
	prefix := "/v1/" + mount + "/data/"
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/auth/token/lookup-self":
			if r.Header.Get("X-Vault-Token") != token {
				writeOpenBaoError(w, http.StatusForbidden, "permission denied")
				return
			}
			writeOpenBaoJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"renewable": true, "ttl": 3600}})
		case r.URL.Path == "/v1/auth/token/renew-self":
			requestToken := r.Header.Get("X-Vault-Token")
			if requestToken == "" {
				writeOpenBaoError(w, http.StatusForbidden, "missing token")
				return
			}
			writeOpenBaoJSON(w, http.StatusOK, openBaoAuthPayload(requestToken))
		case strings.HasPrefix(r.URL.Path, prefix):
			if r.Header.Get("X-Vault-Token") != token {
				writeOpenBaoError(w, http.StatusForbidden, "permission denied")
				return
			}
			name := strings.TrimPrefix(r.URL.Path, prefix)
			path, ok := paths[name]
			if !ok {
				writeOpenBaoError(w, http.StatusNotFound, "")
				return
			}
			if path.status != 0 && path.status != http.StatusOK {
				writeOpenBaoError(w, path.status, path.message)
				return
			}
			writeOpenBaoJSON(w, http.StatusOK, openBaoKVPayload(path.data))
		default:
			writeOpenBaoError(w, http.StatusNotFound, "unsupported path")
		}
	}))
}

var _ = Describe("OpenBaoConfig", func() {
	DescribeTable("configured",
		func(cfg OpenBaoConfig, expected bool) {
			Expect(cfg.configured()).To(Equal(expected))
		},
		Entry("empty", OpenBaoConfig{}, false),
		Entry("explicit defaults", OpenBaoConfig{
			Addr:                defaultOpenBaoAddr,
			AuthMethod:          defaultOpenBaoAuthMethod,
			MountPath:           defaultOpenBaoMountPath,
			KubernetesTokenPath: defaultOpenBaoKubernetesTokenPath,
		}, false),
		Entry("token", OpenBaoConfig{Token: "t"}, true),
		Entry("role id", OpenBaoConfig{RoleID: "r"}, true),
		Entry("secret id", OpenBaoConfig{SecretID: "s"}, true),
		Entry("kubernetes role", OpenBaoConfig{KubernetesRole: "r"}, true),
		Entry("secret path", OpenBaoConfig{SecretPath: "composeflux"}, true),
		Entry("ca cert", OpenBaoConfig{CACert: "/etc/ssl/bao.pem"}, true),
		Entry("custom address", OpenBaoConfig{Addr: "https://bao.example.com:8200"}, true),
		Entry("custom auth method", OpenBaoConfig{AuthMethod: "approle"}, true),
		Entry("custom mount path", OpenBaoConfig{MountPath: "kv"}, true),
		Entry("custom kubernetes token path", OpenBaoConfig{KubernetesTokenPath: "/tmp/token"}, true),
	)

	DescribeTable("validate",
		func(cfg OpenBaoConfig, errSubstring string) {
			err := cfg.validate()
			if errSubstring == "" {
				Expect(err).NotTo(HaveOccurred())
				return
			}
			Expect(err).To(MatchError(ContainSubstring(errSubstring)))
		},
		Entry("valid token auth", OpenBaoConfig{Token: "t", SecretPath: "composeflux"}, ""),
		Entry("valid token auth with padded method", OpenBaoConfig{AuthMethod: " Token ", Token: "t", SecretPath: "composeflux"}, ""),
		Entry("valid approle auth", OpenBaoConfig{AuthMethod: "AppRole", RoleID: "r", SecretID: "s", SecretPath: "/a, /b"}, ""),
		Entry("valid kubernetes auth", OpenBaoConfig{AuthMethod: "kubernetes", KubernetesRole: "r", SecretPath: "composeflux"}, ""),
		Entry("missing token", OpenBaoConfig{SecretPath: "composeflux"}, "--openbao-token"),
		Entry("approle missing credentials", OpenBaoConfig{AuthMethod: "approle", SecretPath: "composeflux"}, "--openbao-role-id, --openbao-secret-id"),
		Entry("approle missing secret id", OpenBaoConfig{AuthMethod: "approle", RoleID: "r", SecretPath: "composeflux"}, "approle auth requires"),
		Entry("kubernetes missing role", OpenBaoConfig{AuthMethod: "kubernetes", SecretPath: "composeflux"}, "--openbao-kubernetes-role"),
		Entry("unknown auth method", OpenBaoConfig{AuthMethod: "ldap", Token: "t", SecretPath: "composeflux"}, "unsupported openbao auth method"),
		Entry("missing secret path", OpenBaoConfig{Token: "t"}, "--openbao-secret-path"),
		Entry("blank secret paths", OpenBaoConfig{Token: "t", SecretPath: " , / "}, "--openbao-secret-path"),
		Entry("empty mount path", OpenBaoConfig{Token: "t", SecretPath: "composeflux", MountPath: "/"}, "mount path must not be empty"),
	)

	It("normalizes defaults and trims path settings", func() {
		cfg := OpenBaoConfig{AuthMethod: " Approle ", MountPath: "/kv/", SecretPath: " /shared , /app/ "}.normalized()
		Expect(cfg.Addr).To(Equal(defaultOpenBaoAddr))
		Expect(cfg.AuthMethod).To(Equal("approle"))
		Expect(cfg.MountPath).To(Equal("kv"))
		Expect(cfg.KubernetesTokenPath).To(Equal(defaultOpenBaoKubernetesTokenPath))
		Expect(parseOpenBaoSecretPaths(cfg.SecretPath)).To(Equal([]string{"shared", "app"}))
	})
})

var _ = Describe("parseOpenBaoSecretPaths", func() {
	DescribeTable("normalizes paths",
		func(value string, expected []string) {
			Expect(parseOpenBaoSecretPaths(value)).To(Equal(expected))
		},
		Entry("empty", "", nil),
		Entry("only slashes", " / , // ", nil),
		Entry("trims whitespace and slashes", " /shared , ,/app/ ", []string{"shared", "app"}),
		Entry("keeps existing paths", "a,b/c", []string{"a", "b/c"}),
	)
})

var _ = Describe("openBaoScalarString", func() {
	DescribeTable("converts scalar values",
		func(value any, expected string, ok bool) {
			result, converted := openBaoScalarString(value)
			Expect(result).To(Equal(expected))
			Expect(converted).To(Equal(ok))
		},
		Entry("string", "value", "value", true),
		Entry("empty string", "", "", true),
		Entry("bool", true, "true", true),
		Entry("json number", json.Number("42"), "42", true),
		Entry("float", 1.5, "1.5", true),
		Entry("map", map[string]any{"a": "b"}, "", false),
		Entry("slice", []any{"a"}, "", false),
		Entry("nil", nil, "", false),
	)
})

var _ = Describe("openBaoClient", func() {
	var (
		ctx    context.Context
		cancel context.CancelFunc
	)

	BeforeEach(func() {
		ctx, cancel = context.WithCancel(context.Background())
		DeferCleanup(cancel)
	})

	startServer := func(mount, token string, paths map[string]fakeOpenBaoPath) *httptest.Server {
		server := newFakeOpenBaoServer(mount, token, paths)
		DeferCleanup(server.Close)
		return server
	}

	newClient := func(server *httptest.Server, cfg OpenBaoConfig) Client {
		cfg.Addr = server.URL
		client, err := NewOpenBaoClient(ctx, cfg)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(client.Close)
		return client
	}

	Describe("FetchAll", func() {
		It("merges paths with later paths taking precedence and converts scalars", func() {
			server := startServer("secret", "test-token", map[string]fakeOpenBaoPath{
				"shared": {data: map[string]any{
					"A":      "shared-a",
					"B":      "shared-b",
					"COUNT":  42,
					"FLAG":   true,
					"EMPTY":  "",
					"NESTED": map[string]any{"x": "y"},
				}},
				"app": {data: map[string]any{"B": "app-b"}},
			})
			client := newClient(server, OpenBaoConfig{Token: "test-token", SecretPath: "/shared,/app"})

			result, err := client.FetchAll()
			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(HaveLen(5))
			Expect(*result["A"]).To(Equal("shared-a"))
			Expect(*result["B"]).To(Equal("app-b"))
			Expect(*result["COUNT"]).To(Equal("42"))
			Expect(*result["FLAG"]).To(Equal("true"))
			Expect(*result["EMPTY"]).To(BeEmpty())
			Expect(result).NotTo(HaveKey("NESTED"))
		})

		It("keeps successful paths when another path fails", func() {
			server := startServer("secret", "test-token", map[string]fakeOpenBaoPath{
				"shared": {status: http.StatusForbidden, message: "permission denied"},
				"app":    {data: map[string]any{"A": "app-a"}},
			})
			client := newClient(server, OpenBaoConfig{Token: "test-token", SecretPath: "shared,app"})

			result, err := client.FetchAll()
			Expect(err).NotTo(HaveOccurred())
			Expect(result).To(HaveLen(1))
			Expect(*result["A"]).To(Equal("app-a"))
		})

		It("fails when every path fails", func() {
			server := startServer("secret", "test-token", map[string]fakeOpenBaoPath{
				"shared": {status: http.StatusForbidden, message: "permission denied"},
				"app":    {status: http.StatusForbidden, message: "permission denied"},
			})
			client := newClient(server, OpenBaoConfig{Token: "test-token", SecretPath: "shared,app"})

			_, err := client.FetchAll()
			Expect(err).To(MatchError(ContainSubstring("all configured paths")))
		})

		It("reads from a custom KV mount path", func() {
			server := startServer("kv", "test-token", map[string]fakeOpenBaoPath{
				"composeflux": {data: map[string]any{"A": "a"}},
			})
			client := newClient(server, OpenBaoConfig{Token: "test-token", MountPath: "/kv/", SecretPath: "composeflux"})

			result, err := client.FetchAll()
			Expect(err).NotTo(HaveOccurred())
			Expect(*result["A"]).To(Equal("a"))
		})
	})

	Describe("Get", func() {
		It("returns the value from the first path that contains the key", func() {
			server := startServer("secret", "test-token", map[string]fakeOpenBaoPath{
				"shared": {data: map[string]any{"KEY": "shared", "OTHER": "x"}},
				"app":    {data: map[string]any{"KEY": "app"}},
			})
			client := newClient(server, OpenBaoConfig{Token: "test-token", SecretPath: "shared,app"})

			value, err := client.Get("KEY")
			Expect(err).NotTo(HaveOccurred())
			Expect(value).To(Equal("shared"))
		})

		It("skips failed paths and returns empty values that exist", func() {
			server := startServer("secret", "test-token", map[string]fakeOpenBaoPath{
				"shared": {status: http.StatusForbidden, message: "permission denied"},
				"app":    {data: map[string]any{"KEY": "app"}},
			})
			client := newClient(server, OpenBaoConfig{Token: "test-token", SecretPath: "shared,app"})

			value, err := client.Get("KEY")
			Expect(err).NotTo(HaveOccurred())
			Expect(value).To(Equal("app"))
		})

		It("rejects non-scalar values", func() {
			server := startServer("secret", "test-token", map[string]fakeOpenBaoPath{
				"app": {data: map[string]any{"NESTED": map[string]any{"a": "b"}}},
			})
			client := newClient(server, OpenBaoConfig{Token: "test-token", SecretPath: "app"})

			_, err := client.Get("NESTED")
			Expect(err).To(MatchError(ContainSubstring("not a scalar value")))
		})

		It("fails when no path contains the key", func() {
			server := startServer("secret", "test-token", map[string]fakeOpenBaoPath{
				"app": {data: map[string]any{"OTHER": "value"}},
			})
			client := newClient(server, OpenBaoConfig{Token: "test-token", SecretPath: "app"})

			_, err := client.Get("MISSING")
			Expect(err).To(MatchError(ContainSubstring(`secret "MISSING" not found in any configured path`)))
		})
	})

	Describe("authentication", func() {
		It("returns token authentication errors", func() {
			server := startServer("secret", "test-token", nil)
			_, err := NewOpenBaoClient(ctx, OpenBaoConfig{Addr: server.URL, Token: "bad-token", SecretPath: "composeflux"})
			Expect(err).To(MatchError(ContainSubstring("failed to authenticate to OpenBao")))
		})

		It("logs in with AppRole, renews the token, and uses the issued token", func() {
			loginBodies := make(chan map[string]string, 1)
			renewals := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/auth/approle/login":
					body := map[string]string{}
					_ = json.NewDecoder(r.Body).Decode(&body)
					loginBodies <- body
					if body["role_id"] != "role-id" || body["secret_id"] != "secret-id" {
						writeOpenBaoError(w, http.StatusBadRequest, "invalid role or secret ID")
						return
					}
					writeOpenBaoJSON(w, http.StatusOK, openBaoAuthPayload("approle-token"))
				case "/v1/auth/token/renew-self":
					if r.Header.Get("X-Vault-Token") != "approle-token" {
						writeOpenBaoError(w, http.StatusForbidden, "permission denied")
						return
					}
					select {
					case renewals <- struct{}{}:
					default:
					}
					writeOpenBaoJSON(w, http.StatusOK, openBaoAuthPayload("approle-token"))
				case "/v1/secret/data/app":
					if r.Header.Get("X-Vault-Token") != "approle-token" {
						writeOpenBaoError(w, http.StatusForbidden, "permission denied")
						return
					}
					writeOpenBaoJSON(w, http.StatusOK, openBaoKVPayload(map[string]any{"A": "app-a"}))
				default:
					writeOpenBaoError(w, http.StatusNotFound, "unsupported path")
				}
			}))
			DeferCleanup(server.Close)

			client, err := NewOpenBaoClient(ctx, OpenBaoConfig{
				Addr: server.URL, AuthMethod: "approle", RoleID: "role-id", SecretID: "secret-id", SecretPath: "app",
			})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(client.Close)

			Expect(<-loginBodies).To(Equal(map[string]string{"role_id": "role-id", "secret_id": "secret-id"}))
			Eventually(func() bool {
				select {
				case <-renewals:
					return true
				default:
					return false
				}
			}).Should(BeTrue())
			result, err := client.FetchAll()
			Expect(err).NotTo(HaveOccurred())
			Expect(*result["A"]).To(Equal("app-a"))
		})

		It("returns AppRole authentication errors", func() {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeOpenBaoError(w, http.StatusBadRequest, "invalid role or secret ID")
			}))
			DeferCleanup(server.Close)

			_, err := NewOpenBaoClient(ctx, OpenBaoConfig{
				Addr: server.URL, AuthMethod: "approle", RoleID: "role-id", SecretID: "wrong", SecretPath: "app",
			})
			Expect(err).To(MatchError(ContainSubstring("failed to authenticate to OpenBao")))
			Expect(err).To(MatchError(ContainSubstring("invalid role or secret ID")))
		})

		It("logs in with Kubernetes auth reading the service account token", func() {
			tokenPath := filepath.Join(GinkgoT().TempDir(), "token")
			Expect(os.WriteFile(tokenPath, []byte("sa-jwt\n"), 0o600)).To(Succeed())

			loginBodies := make(chan map[string]string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/auth/kubernetes/login":
					body := map[string]string{}
					_ = json.NewDecoder(r.Body).Decode(&body)
					loginBodies <- body
					if body["role"] != "composeflux" || body["jwt"] != "sa-jwt" {
						writeOpenBaoError(w, http.StatusBadRequest, "invalid JWT")
						return
					}
					writeOpenBaoJSON(w, http.StatusOK, openBaoAuthPayload("k8s-token"))
				case "/v1/auth/token/renew-self":
					if r.Header.Get("X-Vault-Token") != "k8s-token" {
						writeOpenBaoError(w, http.StatusForbidden, "permission denied")
						return
					}
					writeOpenBaoJSON(w, http.StatusOK, openBaoAuthPayload("k8s-token"))
				case "/v1/secret/data/app":
					if r.Header.Get("X-Vault-Token") != "k8s-token" {
						writeOpenBaoError(w, http.StatusForbidden, "permission denied")
						return
					}
					writeOpenBaoJSON(w, http.StatusOK, openBaoKVPayload(map[string]any{"A": "app-a"}))
				default:
					writeOpenBaoError(w, http.StatusNotFound, "unsupported path")
				}
			}))
			DeferCleanup(server.Close)

			client, err := NewOpenBaoClient(ctx, OpenBaoConfig{
				Addr: server.URL, AuthMethod: "kubernetes", KubernetesRole: "composeflux",
				KubernetesTokenPath: tokenPath, SecretPath: "app",
			})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(client.Close)

			Expect(<-loginBodies).To(Equal(map[string]string{"role": "composeflux", "jwt": "sa-jwt"}))
			result, err := client.FetchAll()
			Expect(err).NotTo(HaveOccurred())
			Expect(*result["A"]).To(Equal("app-a"))
		})

		It("returns Kubernetes authentication errors for a missing token file", func() {
			server := startServer("secret", "test-token", nil)
			_, err := NewOpenBaoClient(ctx, OpenBaoConfig{
				Addr: server.URL, AuthMethod: "kubernetes", KubernetesRole: "composeflux",
				KubernetesTokenPath: filepath.Join(GinkgoT().TempDir(), "missing"), SecretPath: "app",
			})
			Expect(err).To(MatchError(ContainSubstring("failed to authenticate to OpenBao")))
			Expect(err).To(MatchError(ContainSubstring("failed to read Kubernetes service account token")))
		})

		It("rejects an empty Kubernetes token file", func() {
			tokenPath := filepath.Join(GinkgoT().TempDir(), "token")
			Expect(os.WriteFile(tokenPath, []byte(" \n"), 0o600)).To(Succeed())

			_, err := NewOpenBaoClient(ctx, OpenBaoConfig{
				AuthMethod: "kubernetes", KubernetesRole: "composeflux", KubernetesTokenPath: tokenPath, SecretPath: "app",
			})
			Expect(err).To(MatchError(ContainSubstring("is empty")))
		})

		It("rejects an unreadable CA certificate", func() {
			_, err := NewOpenBaoClient(ctx, OpenBaoConfig{
				Token: "t", SecretPath: "app", CACert: filepath.Join(GinkgoT().TempDir(), "missing.pem"),
			})
			Expect(err).To(MatchError(ContainSubstring("failed to configure OpenBao TLS")))
		})

		It("returns configuration validation errors", func() {
			_, err := New(ctx, Config{OpenBao: OpenBaoConfig{Token: "t"}})
			Expect(err).To(MatchError(ContainSubstring("openbao provider requires: --openbao-secret-path")))
		})

		It("is selected by New for an OpenBao configuration", func() {
			server := startServer("secret", "test-token", map[string]fakeOpenBaoPath{
				"app": {data: map[string]any{"A": "a"}},
			})

			client, err := New(ctx, Config{OpenBao: OpenBaoConfig{
				Addr: server.URL, Token: "test-token", SecretPath: "app",
			}})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(client.Close)
			Expect(client).To(BeAssignableToTypeOf(&openBaoClient{}))

			result, err := client.FetchAll()
			Expect(err).NotTo(HaveOccurred())
			Expect(*result["A"]).To(Equal("a"))
		})
	})
})
