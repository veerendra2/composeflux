package reconcile

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/compose-spec/compose-go/v2/cli"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"

	"github.com/veerendra2/composeflux/pkg/dockercompose"
)

// fixture is a temporary Git checkout with mocked integration clients.
type fixture struct {
	repo      string
	stackRoot string
	docker    *MockDockerClient
	git       *MockGitClient
	encrypted *MockEncryptedSecretsClient
	external  *MockExternalSecretsClient
}

func newFixture() *fixture {
	repo, err := filepath.EvalSymlinks(GinkgoT().TempDir())
	Expect(err).NotTo(HaveOccurred())
	ctrl := gomock.NewController(GinkgoT())
	f := &fixture{
		repo:      repo,
		stackRoot: filepath.Join(repo, "stacks"),
		docker:    NewMockDockerClient(ctrl),
		git:       NewMockGitClient(ctrl),
		encrypted: NewMockEncryptedSecretsClient(ctrl),
		external:  NewMockExternalSecretsClient(ctrl),
	}
	Expect(os.MkdirAll(f.stackRoot, 0o755)).To(Succeed())
	f.git.EXPECT().Path().Return(repo).AnyTimes()
	f.docker.EXPECT().LoadProject(gomock.Any(), gomock.Any()).DoAndReturn(loadProject).AnyTimes()
	return f
}

// reconciler builds a reconciler without secret providers unless they are passed explicitly.
func (f *fixture) reconciler(options ...func(*Reconciler)) *Reconciler {
	r, err := New(Config{StackPath: "stacks", ConfigFile: "stack.yml", GitInterval: time.Minute}, nil, nil, f.git, f.docker)
	Expect(err).NotTo(HaveOccurred())
	for _, option := range options {
		option(r)
	}
	return r
}

func (f *fixture) withEncryptedSecrets(r *Reconciler) { r.encClient = f.encrypted }
func (f *fixture) withExternalSecrets(r *Reconciler)  { r.extClient = f.external }

// write creates a repository file, creating parent directories as needed.
func (f *fixture) write(path, content string) string {
	path = filepath.Join(f.repo, path)
	Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(Succeed())
	Expect(os.WriteFile(path, []byte(content), 0o644)).To(Succeed())
	return path
}

// stack writes stacks/<name>/compose.yml.
func (f *fixture) stack(name, compose string) string {
	return f.write(filepath.Join("stacks", name, "compose.yml"), compose)
}

// running reports Docker stacks and their containers for every List and Ps call.
func (f *fixture) running(stacks map[string][]api.ContainerSummary) {
	var list []api.Stack
	for name := range stacks {
		list = append(list, api.Stack{Name: name})
	}
	f.docker.EXPECT().List(gomock.Any()).Return(list, nil).AnyTimes()
	f.docker.EXPECT().Ps(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, name string) ([]api.ContainerSummary, error) {
			return stacks[name], nil
		}).AnyTimes()
}

// loadProject mirrors dockercompose.Client.LoadProject without a Docker daemon.
func loadProject(ctx context.Context, cfg dockercompose.ComposeConfig) (*types.Project, error) {
	options, err := cli.NewProjectOptions(cfg.ComposeFiles,
		cli.WithWorkingDirectory(cfg.WorkingDir),
		cli.WithEnv(cfg.Env),
		cli.WithInterpolation(true),
		cli.WithNormalization(true),
		cli.WithResolvedPaths(true),
	)
	if err != nil {
		return nil, err
	}
	return options.LoadProject(ctx)
}

// loadStack loads a fixture stack's Compose project without secrets.
func (f *fixture) loadStack(name string) *types.Project {
	cfg, err := buildComposeConfig(filepath.Join(f.stackRoot, name), nil)
	Expect(err).NotTo(HaveOccurred())
	project, err := loadProject(context.Background(), cfg)
	Expect(err).NotTo(HaveOccurred())
	return project
}

// projectDigest returns the desired configuration digest for a fixture stack.
func (f *fixture) projectDigest(name string) string {
	digest, err := configDigest(f.loadStack(name))
	Expect(err).NotTo(HaveOccurred())
	return digest
}

// projectDigestWithEnv returns the desired configuration digest for a fixture stack with environment values.
func (f *fixture) projectDigestWithEnv(name string, env ...string) string {
	cfg, err := buildComposeConfig(filepath.Join(f.stackRoot, name), env)
	Expect(err).NotTo(HaveOccurred())
	project, err := loadProject(context.Background(), cfg)
	Expect(err).NotTo(HaveOccurred())
	digest, err := configDigest(project)
	Expect(err).NotTo(HaveOccurred())
	return digest
}

// upToDate returns healthy managed containers matching every service of a fixture stack.
func (f *fixture) upToDate(name string) []api.ContainerSummary {
	project := f.loadStack(name)
	digest, err := configDigest(project)
	Expect(err).NotTo(HaveOccurred())
	containers := make([]api.ContainerSummary, 0, len(project.Services))
	for service := range project.Services {
		containers = append(containers, managedContainer(service, digest))
	}
	return containers
}

// captureLogs redirects the default logger to a buffer for the current spec.
func captureLogs() *bytes.Buffer {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	DeferCleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func managed(state container.ContainerState, health container.HealthStatus) api.ContainerSummary {
	return api.ContainerSummary{Service: "web", State: state, Health: health, Labels: map[string]string{LabelManaged: ValueTrue}}
}

func managedContainer(service, configHash string) api.ContainerSummary {
	return api.ContainerSummary{
		Service: service,
		State:   StateRunning,
		Labels:  map[string]string{LabelManaged: ValueTrue, LabelConfigHash: configHash},
	}
}

func healthy() []api.ContainerSummary { return []api.ContainerSummary{managed(StateRunning, "")} }
func unhealthy() []api.ContainerSummary {
	return []api.ContainerSummary{managed(StateRunning, Unhealthy)}
}

const webService = "services:\n  web:\n    image: nginx\n"
const suspendedService = "services:\n  web:\n    image: nginx\n    labels:\n      composeflux.health.suspend: \"true\"\n"
