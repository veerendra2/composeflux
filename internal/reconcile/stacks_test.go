package reconcile

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"
)

var _ = Describe("stack discovery", func() {
	var f *fixture

	BeforeEach(func() {
		f = newFixture()
	})

	Describe("buildComposeConfig", func() {
		It("adds override files after the primary Compose file", func() {
			compose := f.write("stacks/app/compose.yaml", webService)
			override := f.write("stacks/app/compose.override.yml", webService)

			cfg, err := buildComposeConfig(filepath.Dir(compose), []string{"A=1"})
			Expect(err).NotTo(HaveOccurred())
			Expect(cfg.ComposeFiles).To(Equal([]string{compose, override}))
			Expect(cfg.WorkingDir).To(Equal(filepath.Dir(compose)))
			Expect(cfg.Env).To(Equal([]string{"A=1"}))
		})

		It("fails without a primary Compose file", func() {
			f.write("stacks/app/compose.override.yml", webService)
			_, err := buildComposeConfig(filepath.Join(f.stackRoot, "app"), nil)
			Expect(err).To(MatchError(ContainSubstring("no compose files found")))
		})
	})

	Describe("discoverComposeStacks", func() {
		It("returns directories with Compose files and ignores everything else", func() {
			f.stack("app", webService)
			f.stack("db", webService)
			f.write("stacks/docs/README.md", "")
			f.write("stacks/stack.yml", "")

			stacks, err := discoverComposeStacks(f.stackRoot, []string{"A=1"})
			Expect(err).NotTo(HaveOccurred())
			Expect(stacks).To(HaveLen(2))
			Expect(stacks[0].WorkingDir).To(Equal(filepath.Join(f.stackRoot, "app")))
			Expect(stacks[1].WorkingDir).To(Equal(filepath.Join(f.stackRoot, "db")))
			Expect(stacks[1].Env).To(Equal([]string{"A=1"}))
		})

		It("fails when the stack root cannot be read", func() {
			_, err := discoverComposeStacks(filepath.Join(f.stackRoot, "missing"), nil)
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("getStackStates", func() {
		var ctx context.Context

		BeforeEach(func() {
			ctx = context.Background()
		})

		It("reports health for managed stacks only", func() {
			f.docker.EXPECT().List(ctx).Return([]api.Stack{{Name: "ok"}, {Name: "sick"}, {Name: "foreign"}, {Name: "empty"}}, nil)
			f.docker.EXPECT().Ps(ctx, "ok").Return(healthy(), nil)
			f.docker.EXPECT().Ps(ctx, "sick").Return(append(healthy(), unhealthy()...), nil)
			f.docker.EXPECT().Ps(ctx, "foreign").Return([]api.ContainerSummary{{State: StateRunning}}, nil)
			f.docker.EXPECT().Ps(ctx, "empty").Return(nil, nil)

			states, err := f.reconciler().getStackStates(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(states).To(Equal(StackStateMap{
				"ok":   {Healthy: true, Containers: []ContainerInfo{{Service: "web"}}},
				"sick": {Healthy: false, Containers: []ContainerInfo{{Service: "web"}, {Service: "web"}}},
			}))
		})

		It("records every managed container's service and config hash", func() {
			f.docker.EXPECT().List(ctx).Return([]api.Stack{{Name: "app"}}, nil)
			f.docker.EXPECT().Ps(ctx, "app").Return([]api.ContainerSummary{
				{Service: "web", State: StateRunning, Labels: map[string]string{LabelManaged: ValueTrue, LabelConfigHash: "hash-a"}},
				{Service: "api", State: StateRunning, Labels: map[string]string{LabelManaged: ValueTrue, LabelConfigHash: "hash-b"}},
				{Service: "oneoff", State: StateRunning},
			}, nil)

			states, err := f.reconciler().getStackStates(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(states["app"].Containers).To(Equal([]ContainerInfo{
				{Service: "web", ConfigHash: "hash-a"},
				{Service: "api", ConfigHash: "hash-b"},
			}))
		})

		It("returns list errors", func() {
			f.docker.EXPECT().List(gomock.Any()).Return(nil, errors.New("daemon down"))
			_, err := f.reconciler().getStackStates(ctx)
			Expect(err).To(MatchError("daemon down"))
		})

		It("returns container listing errors", func() {
			f.docker.EXPECT().List(ctx).Return([]api.Stack{{Name: "ok"}, {Name: "broken"}}, nil)
			f.docker.EXPECT().Ps(ctx, "ok").Return(healthy(), nil)
			f.docker.EXPECT().Ps(ctx, "broken").Return(nil, errors.New("daemon error"))
			_, err := f.reconciler().getStackStates(ctx)
			Expect(err).To(MatchError("failed to list containers for stack broken: daemon error"))
		})

		DescribeTable("bases management and health on managed containers independent of listing order",
			func(first, second api.ContainerSummary) {
				f.docker.EXPECT().List(ctx).Return([]api.Stack{{Name: "app"}}, nil)
				f.docker.EXPECT().Ps(ctx, "app").Return([]api.ContainerSummary{first, second}, nil)

				states, err := f.reconciler().getStackStates(ctx)
				Expect(err).NotTo(HaveOccurred())
				Expect(states["app"].Healthy).To(BeTrue())
				Expect(states["app"].Containers).To(Equal([]ContainerInfo{{Service: "web", ConfigHash: "hash"}}))
			},
			Entry("exited unmanaged one-off first",
				api.ContainerSummary{Service: "oneoff", State: StateExited, ExitCode: 1},
				managedContainer("web", "hash")),
			Entry("exited unmanaged one-off last",
				managedContainer("web", "hash"),
				api.ContainerSummary{Service: "oneoff", State: StateExited, ExitCode: 1}),
		)

		It("ignores an unmanaged one-off when checking health", func() {
			f.docker.EXPECT().List(ctx).Return([]api.Stack{{Name: "app"}}, nil)
			f.docker.EXPECT().Ps(ctx, "app").Return([]api.ContainerSummary{
				{Service: "oneoff", State: StateRunning},
				managedContainer("web", "hash"),
			}, nil)

			states, err := f.reconciler().getStackStates(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(states["app"].Healthy).To(BeTrue())
		})
	})
})

var _ = DescribeTable("stackDrifted",
	func(info StackInfo, digest string, services []string, expected bool) {
		project := &types.Project{Services: types.Services{}}
		for _, service := range services {
			project.Services[service] = types.ServiceConfig{}
		}
		Expect(stackDrifted(info, project, digest)).To(Equal(expected))
	},
	Entry("matching hash and service",
		StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "hash"}}}, "hash", []string{"web"}, false),
	Entry("missing hash",
		StackInfo{Containers: []ContainerInfo{{Service: "web"}}}, "hash", []string{"web"}, true),
	Entry("mismatched hash",
		StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "old"}}}, "hash", []string{"web"}, true),
	Entry("mismatched later container",
		StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "hash"}, {Service: "web", ConfigHash: "old"}}}, "hash", []string{"web"}, true),
	Entry("desired service missing a container",
		StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "hash"}}}, "hash", []string{"web", "api"}, true),
	Entry("orphan container with matching hash is ignored",
		StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "hash"}, {Service: "old", ConfigHash: "hash"}}}, "hash", []string{"web"}, false),
	Entry("orphan container with stale hash is ignored",
		StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "hash"}, {Service: "old", ConfigHash: "stale"}}}, "hash", []string{"web"}, false),
	Entry("orphan container with missing hash is ignored",
		StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "hash"}, {Service: "old"}}}, "hash", []string{"web"}, false),
)

var _ = DescribeTable("stackDrifted with zero-scale services",
	func(service types.ServiceConfig, expected bool) {
		project := &types.Project{Services: types.Services{
			"web":    {Image: "nginx"},
			"worker": service,
		}}
		info := StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "hash"}}}
		Expect(stackDrifted(info, project, "hash")).To(Equal(expected))
	},
	Entry("scale zero service without a container is not drifted", types.ServiceConfig{Scale: new(0)}, false),
	Entry("replicas zero service without a container is not drifted", types.ServiceConfig{Deploy: &types.DeployConfig{Replicas: new(0)}}, false),
	Entry("positive replica service without a container is drifted", types.ServiceConfig{Deploy: &types.DeployConfig{Replicas: new(2)}}, true),
)

var _ = DescribeTable("isContainerHealthy",
	func(state, health string, exitCode int, init bool, expected bool) {
		c := api.ContainerSummary{
			State:    container.ContainerState(state),
			Health:   container.HealthStatus(health),
			ExitCode: exitCode,
			Labels:   map[string]string{},
		}
		if init {
			c.Labels[LabelInit] = ValueTrue
		}
		Expect(isContainerHealthy(c)).To(Equal(expected))
	},
	Entry("running without health check", StateRunning, "", 0, false, true),
	Entry("running and healthy", StateRunning, "healthy", 0, false, true),
	Entry("running and starting", StateRunning, "starting", 0, false, true),
	Entry("running and unhealthy", StateRunning, Unhealthy, 0, false, false),
	Entry("exited service", StateExited, "", 0, false, false),
	Entry("successful init container", StateExited, "", 0, true, true),
	Entry("failed init container", StateExited, "", 1, true, false),
	Entry("restarting init container", "restarting", "", 0, true, false),
)
