package reconcile

import (
	"context"
	"errors"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"

	"github.com/veerendra2/composeflux/pkg/gitrepo"
)

// named matches a Compose project by name.
func named(name string) gomock.Matcher {
	return gomock.Cond(func(project *types.Project) bool { return project.Name == name })
}

func change(path string, action gitrepo.ChangeAction) []gitrepo.FileChange {
	return []gitrepo.FileChange{{Path: path, Action: action}}
}

var _ = Describe("GitSync", func() {
	var (
		ctx context.Context
		f   *fixture
		r   *Reconciler
	)

	BeforeEach(func() {
		ctx = context.Background()
		f = newFixture()
		r = f.reconciler()
	})

	pullNothing := func() { f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil) }

	It("deploys new stacks in startup order and prunes removed managed stacks", func() {
		f.write("stacks/stack.yml", "startup_order: [db, app, missing, ../escape]\n")
		f.stack("app", webService)
		f.stack("db", webService)
		digest := f.projectDigest("app")
		f.running(map[string][]api.ContainerSummary{"old": healthy(), "foreign": {{State: StateRunning}}})
		pullNothing()
		gomock.InOrder(
			f.docker.EXPECT().Build(ctx, named("db")).Return(nil),
			f.docker.EXPECT().Up(ctx, named("db")).Return(nil),
			f.docker.EXPECT().Build(ctx, named("app")).Return(nil),
			f.docker.EXPECT().Up(ctx, named("app")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelManaged, ValueTrue))
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, digest))
				return nil
			}),
			f.docker.EXPECT().Down(ctx, "old").Return(nil),
		)
		r.healthFailCounts["app"] = 2

		Expect(r.GitSync(ctx, false)).To(Succeed())
		Expect(r.hasPendingGitSync()).To(BeFalse())
		Expect(r.healthFailCounts).To(BeEmpty())
	})

	It("writes the config hash label to every deployed service", func() {
		f.stack("app", "services:\n  web:\n    image: nginx\n  api:\n    image: busybox\n")
		f.running(nil)
		digest := f.projectDigest("app")
		pullNothing()
		f.docker.EXPECT().Build(ctx, named("app")).Return(nil)
		f.docker.EXPECT().Up(ctx, named("app")).DoAndReturn(func(_ context.Context, project *types.Project) error {
			for _, service := range project.Services {
				Expect(service.Labels).To(HaveKeyWithValue(LabelManaged, ValueTrue))
				Expect(service.Labels).To(HaveKeyWithValue(LabelConfigHash, digest))
			}
			return nil
		})
		Expect(r.GitSync(ctx, false)).To(Succeed())
	})

	Context("with running healthy stacks", func() {
		BeforeEach(func() {
			f.stack("app", webService)
			f.write("stacks/built/Dockerfile", "FROM scratch\n")
			f.stack("built", "services:\n  web:\n    build: .\n")
			f.running(map[string][]api.ContainerSummary{"app": f.upToDate("app"), "built": f.upToDate("built")})
		})

		It("leaves unchanged stacks alone", func() {
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("ignores unrelated changes", func() {
			f.git.EXPECT().Pull(ctx).Return(change("README.md", gitrepo.ChangeActionUpdate), nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("redeploys without rebuilding when an image-only stack changes", func() {
			f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
			f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("rebuilds when a build input changes", func() {
			f.git.EXPECT().Pull(ctx).Return(change("stacks/built/Dockerfile", gitrepo.ChangeActionUpdate), nil)
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).Return(nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("redeploys every stack when forced", func() {
			pullNothing()
			f.docker.EXPECT().Build(ctx, gomock.Any()).Return(nil).Times(2)
			f.docker.EXPECT().Up(ctx, gomock.Any()).Return(nil).Times(2)
			Expect(r.GitSync(ctx, true)).To(Succeed())
		})

		It("skips suspended stacks even when forced", func() {
			f.stack("app", suspendedService)
			pullNothing()
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).Return(nil)
			Expect(r.GitSync(ctx, true)).To(Succeed())
		})

		It("skips stacks that fail to load and does not retry them without a later change", func() {
			f.stack("app", "name: renamed\n"+webService)
			f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
			Expect(r.hasPendingGitSync()).To(BeFalse())

			f.stack("app", webService)
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("retries only failed stacks on the next sync", func() {
			f.git.EXPECT().Pull(ctx).Return(append(
				change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate),
				change("stacks/built/Dockerfile", gitrepo.ChangeActionUpdate)...), nil)
			f.docker.EXPECT().Build(ctx, named("built")).Return(errors.New("build failed"))
			f.docker.EXPECT().Up(ctx, named("app")).Return(errors.New("port in use"))

			err := r.GitSync(ctx, false)
			Expect(err).To(MatchError(ContainSubstring("failed to build stack built: build failed")))
			Expect(err).To(MatchError(ContainSubstring("failed to deploy stack app: port in use")))
			Expect(r.hasPendingGitSync()).To(BeTrue())

			pullNothing()
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
			Expect(r.hasPendingGitSync()).To(BeFalse())
		})

		It("keeps pending changes and force across a Pull error", func() {
			r = f.reconciler(f.withExternalSecrets)
			f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
			f.external.EXPECT().FetchAll().Return(nil, false, errors.New("unauthorized"))
			Expect(r.GitSync(ctx, false)).To(MatchError(ContainSubstring("failed to fetch external secrets")))
			Expect(r.hasPendingGitSync()).To(BeTrue())

			f.git.EXPECT().Pull(ctx).Return(nil, errors.New("network down"))
			Expect(r.GitSync(ctx, true)).To(MatchError("network down"))
			Expect(r.hasPendingGitSync()).To(BeTrue())
			Expect(r.pendingGitSync.changes).To(HaveKey("stacks/app/compose.yml"))
			Expect(r.pendingGitSync.force).To(BeTrue())

			pullNothing()
			f.external.EXPECT().FetchAll().Return(nil, true, nil)
			f.docker.EXPECT().Build(ctx, gomock.Any()).Return(nil).Times(2)
			f.docker.EXPECT().Up(ctx, gomock.Any()).Return(nil).Times(2)
			Expect(r.GitSync(ctx, false)).To(Succeed())
			Expect(r.hasPendingGitSync()).To(BeFalse())
		})

		It("discards pending changes and force when stack.yml fails to load", func() {
			f.write("stacks/stack.yml", "envs: [broken\n")
			f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
			Expect(r.GitSync(ctx, true)).To(MatchError(ContainSubstring("failed to load stack config")))
			Expect(r.hasPendingGitSync()).To(BeFalse())

			f.write("stacks/stack.yml", "")
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
			Expect(r.hasPendingGitSync()).To(BeFalse())
		})

		It("recovers when a later Git change fixes stack.yml and re-selects all stacks", func() {
			f.write("stacks/stack.yml", "envs: [broken\n")
			f.git.EXPECT().Pull(ctx).Return(change("stacks/stack.yml", gitrepo.ChangeActionUpdate), nil)
			Expect(r.GitSync(ctx, false)).To(MatchError(ContainSubstring("failed to load stack config")))
			Expect(r.hasPendingGitSync()).To(BeFalse())

			f.write("stacks/stack.yml", "startup_order: [app, built]\n")
			f.git.EXPECT().Pull(ctx).Return(change("stacks/stack.yml", gitrepo.ChangeActionUpdate), nil)
			gomock.InOrder(
				f.docker.EXPECT().Up(ctx, named("app")).Return(nil),
				f.docker.EXPECT().Up(ctx, named("built")).Return(nil),
			)
			Expect(r.GitSync(ctx, false)).To(Succeed())
			Expect(r.hasPendingGitSync()).To(BeFalse())
		})
	})

	It("keeps pulled changes when Docker state listing fails", func() {
		f.stack("app", webService)
		f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
		f.docker.EXPECT().List(ctx).Return(nil, errors.New("daemon down"))
		Expect(r.GitSync(ctx, false)).To(MatchError("daemon down"))
		Expect(r.hasPendingGitSync()).To(BeTrue())

		pullNothing()
		f.running(map[string][]api.ContainerSummary{"app": healthy()})
		f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
		Expect(r.GitSync(ctx, false)).To(Succeed())
		Expect(r.hasPendingGitSync()).To(BeFalse())
	})

	It("keeps pending changes across a Pull error", func() {
		f.stack("app", webService)
		f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
		f.docker.EXPECT().List(ctx).Return(nil, errors.New("daemon down"))
		Expect(r.GitSync(ctx, false)).To(MatchError("daemon down"))
		Expect(r.hasPendingGitSync()).To(BeTrue())

		f.git.EXPECT().Pull(ctx).Return(nil, errors.New("network down"))
		Expect(r.GitSync(ctx, false)).To(MatchError("network down"))
		Expect(r.hasPendingGitSync()).To(BeTrue())

		pullNothing()
		f.running(map[string][]api.ContainerSummary{"app": healthy()})
		f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
		Expect(r.GitSync(ctx, false)).To(Succeed())
		Expect(r.hasPendingGitSync()).To(BeFalse())
	})

	It("keeps pending changes and force when Docker stack state listing fails", func() {
		f.stack("app", webService)
		f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
		f.docker.EXPECT().List(ctx).Return([]api.Stack{{Name: "app"}}, nil)
		f.docker.EXPECT().Ps(ctx, "app").Return(nil, errors.New("ps failed"))
		Expect(r.GitSync(ctx, true)).To(MatchError("failed to list containers for stack app: ps failed"))
		Expect(r.hasPendingGitSync()).To(BeTrue())
		Expect(r.pendingGitSync.changes).To(HaveKey("stacks/app/compose.yml"))
		Expect(r.pendingGitSync.force).To(BeTrue())

		pullNothing()
		f.running(map[string][]api.ContainerSummary{"app": healthy()})
		f.docker.EXPECT().Build(ctx, named("app")).Return(nil)
		f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
		Expect(r.GitSync(ctx, false)).To(Succeed())
		Expect(r.hasPendingGitSync()).To(BeFalse())
	})

	It("keeps pulled changes when shared external secrets fail to load", func() {
		r = f.reconciler(f.withExternalSecrets)
		f.stack("app", webService)
		f.running(map[string][]api.ContainerSummary{"app": healthy()})
		f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
		f.external.EXPECT().FetchAll().Return(nil, false, errors.New("unauthorized"))
		Expect(r.GitSync(ctx, false)).To(MatchError(ContainSubstring("failed to fetch external secrets")))
		Expect(r.hasPendingGitSync()).To(BeTrue())

		pullNothing()
		f.external.EXPECT().FetchAll().Return(nil, true, nil)
		f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
		Expect(r.GitSync(ctx, false)).To(Succeed())
		Expect(r.hasPendingGitSync()).To(BeFalse())
	})

	It("discards pending changes when stack path resolution fails", func() {
		r.stackPath = "missing"
		f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
		Expect(r.GitSync(ctx, true)).To(MatchError(ContainSubstring("invalid stack path")))
		Expect(r.hasPendingGitSync()).To(BeFalse())

		r.stackPath = "stacks"
		f.running(nil)
		pullNothing()
		Expect(r.GitSync(ctx, false)).To(Succeed())
		Expect(r.hasPendingGitSync()).To(BeFalse())
	})

	It("discards pending changes when the config file path is invalid", func() {
		r.stackConfigFile = "../stack.yml"
		f.git.EXPECT().Pull(ctx).Return(change("stacks/app/compose.yml", gitrepo.ChangeActionUpdate), nil)
		Expect(r.GitSync(ctx, true)).To(MatchError(ContainSubstring("outside stack root")))
		Expect(r.hasPendingGitSync()).To(BeFalse())
	})

	It("redeploys unhealthy stacks", func() {
		f.stack("app", webService)
		f.running(map[string][]api.ContainerSummary{"app": unhealthy()})
		pullNothing()
		f.docker.EXPECT().Build(ctx, named("app")).Return(nil)
		f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
		Expect(r.GitSync(ctx, false)).To(Succeed())
	})

	Context("with configuration drift", func() {
		It("redeploys a drifted stack", func() {
			f.stack("app", webService)
			f.running(map[string][]api.ContainerSummary{"app": {managedContainer("web", "stale")}})
			pullNothing()
			f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("redeploys a drifted stack whose container is missing the config hash label", func() {
			f.stack("app", webService)
			f.running(map[string][]api.ContainerSummary{"app": healthy()})
			pullNothing()
			f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("detects drift on any container, not just the first", func() {
			f.stack("app", webService)
			digest := f.projectDigest("app")
			f.running(map[string][]api.ContainerSummary{"app": {
				managedContainer("web", digest),
				managedContainer("web", "stale"),
			}})
			pullNothing()
			f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("redeploys a stack when a desired service has no container", func() {
			f.stack("app", "services:\n  web:\n    image: nginx\n  api:\n    image: busybox\n")
			f.running(map[string][]api.ContainerSummary{"app": {managedContainer("web", f.projectDigest("app"))}})
			pullNothing()
			f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("does not report Drift for missing containers of zero-scale services", func() {
			f.stack("app", "services:\n  web:\n    image: nginx\n  worker:\n    image: busybox\n    scale: 0\n  batch:\n    image: busybox\n    deploy:\n      replicas: 0\n")
			f.running(map[string][]api.ContainerSummary{"app": {managedContainer("web", f.projectDigest("app"))}})
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("rebuilds a drifted stack that builds images", func() {
			f.write("stacks/built/Dockerfile", "FROM scratch\n")
			f.stack("built", "services:\n  web:\n    build: .\n")
			f.running(map[string][]api.ContainerSummary{"built": {managedContainer("web", "stale")}})
			pullNothing()
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).Return(nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("skips suspended drifted stacks", func() {
			f.stack("app", suspendedService)
			f.running(map[string][]api.ContainerSummary{"app": {managedContainer("web", "stale")}})
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("ignores orphan containers with stale or missing hashes", func() {
			f.stack("app", webService)
			digest := f.projectDigest("app")
			f.running(map[string][]api.ContainerSummary{"app": {
				managedContainer("web", digest),
				managedContainer("old", "stale"),
				managedContainer("deleted", ""),
			}})
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("ignores unmanaged one-off containers", func() {
			f.stack("app", webService)
			f.running(map[string][]api.ContainerSummary{"app": {
				managedContainer("web", f.projectDigest("app")),
				{Service: "oneoff", State: StateRunning},
			}})
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("ignores an exited unmanaged one-off listed before managed containers", func() {
			f.stack("app", webService)
			f.running(map[string][]api.ContainerSummary{"app": {
				{Service: "oneoff", State: StateExited, ExitCode: 1},
				managedContainer("web", f.projectDigest("app")),
			}})
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("writes the pre-build digest label when Build mutates the project", func() {
			f.write("stacks/built/Dockerfile", "FROM scratch\n")
			f.stack("built", "services:\n  web:\n    build: .\n")
			preBuild := f.projectDigest("built")
			running := map[string][]api.ContainerSummary{"built": nil}
			f.running(running)
			pullNothing()
			f.docker.EXPECT().Build(ctx, named("built")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				service := project.Services["web"]
				service.Platform = "linux/amd64"
				project.Services["web"] = service
				return nil
			})
			f.docker.EXPECT().Up(ctx, named("built")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, preBuild))
				return nil
			})
			Expect(r.GitSync(ctx, false)).To(Succeed())

			running["built"] = []api.ContainerSummary{managedContainer("web", preBuild)}
			pullNothing()
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})
	})

	Context("with a buildable stack", func() {
		const buildSecretService = "services:\n  web:\n    build: .\n    environment:\n      TOKEN: ${TOKEN}\n"

		BeforeEach(func() {
			f.write("stacks/built/Dockerfile", "FROM scratch\n")
			f.stack("built", buildSecretService)
			r = f.reconciler(f.withExternalSecrets)
		})

		It("does not stamp an unbuilt digest from a non-build Git selection", func() {
			oldDigest := f.projectDigestWithEnv("built", "TOKEN=one")
			newDigest := f.projectDigestWithEnv("built", "TOKEN=two")
			f.running(map[string][]api.ContainerSummary{"built": {managedContainer("web", oldDigest)}})

			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("one")}, true, nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())

			f.write("stacks/stack.yml", "")
			f.git.EXPECT().Pull(ctx).Return(change("stacks/stack.yml", gitrepo.ChangeActionUpdate), nil)
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("two")}, true, nil)
			f.docker.EXPECT().Up(ctx, named("built")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, ""))
				return nil
			})
			Expect(r.GitSync(ctx, false)).To(Succeed())

			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("two")}, true, nil)
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, newDigest))
				return nil
			})
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("rebuilds on retry when a failed non-build deploy had a cached built digest", func() {
			oldDigest := f.projectDigestWithEnv("built", "TOKEN=one")
			newDigest := f.projectDigestWithEnv("built", "TOKEN=two")
			f.running(map[string][]api.ContainerSummary{"built": {managedContainer("web", oldDigest)}})

			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("one")}, true, nil)
			Expect(r.GitSync(ctx, false)).To(Succeed())

			f.write("stacks/stack.yml", "")
			f.git.EXPECT().Pull(ctx).Return(change("stacks/stack.yml", gitrepo.ChangeActionUpdate), nil)
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("two")}, true, nil)
			f.docker.EXPECT().Up(ctx, named("built")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, ""))
				return errors.New("port in use")
			})
			Expect(r.GitSync(ctx, false)).To(HaveOccurred())

			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("two")}, true, nil)
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, newDigest))
				return nil
			})
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("retries a failed deploy without rebuilding when the built digest matches", func() {
			digest := f.projectDigestWithEnv("built", "TOKEN=one")
			f.running(map[string][]api.ContainerSummary{"built": nil})

			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("one")}, true, nil)
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).Return(errors.New("port in use"))
			Expect(r.GitSync(ctx, false)).To(HaveOccurred())

			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("one")}, true, nil)
			f.docker.EXPECT().Up(ctx, named("built")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, digest))
				return nil
			})
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("rebuilds on retry when the desired digest changed after a successful build", func() {
			digest := f.projectDigestWithEnv("built", "TOKEN=two")
			f.running(map[string][]api.ContainerSummary{"built": nil})

			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("one")}, true, nil)
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).Return(errors.New("port in use"))
			Expect(r.GitSync(ctx, false)).To(HaveOccurred())

			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("two")}, true, nil)
			f.docker.EXPECT().Build(ctx, named("built")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("built")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, digest))
				return nil
			})
			Expect(r.GitSync(ctx, false)).To(Succeed())
		})
	})

	Context("with external secrets", func() {
		const secretService = "services:\n  web:\n    image: nginx\n    environment:\n      TOKEN: ${TOKEN}\n"

		It("skips Drift-only deployment when the external secret snapshot is incomplete", func() {
			f.stack("app", secretService)
			oldDigest := f.projectDigestWithEnv("app", "TOKEN=one")
			f.running(map[string][]api.ContainerSummary{"app": {managedContainer("web", oldDigest)}})
			r = f.reconciler(f.withExternalSecrets)
			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("two")}, false, nil)

			Expect(r.GitSync(ctx, false)).To(Succeed())
		})

		It("still deploys other selection reasons with the partial snapshot", func() {
			f.stack("app", secretService)
			desired := f.projectDigestWithEnv("app", "TOKEN=two")
			f.running(map[string][]api.ContainerSummary{"app": {managedContainer("web", "stale")}})
			r = f.reconciler(f.withExternalSecrets)
			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("two")}, false, nil)
			f.docker.EXPECT().Build(ctx, named("app")).Return(nil)
			f.docker.EXPECT().Up(ctx, named("app")).DoAndReturn(func(_ context.Context, project *types.Project) error {
				Expect(project.Services["web"].Labels).To(HaveKeyWithValue(LabelConfigHash, desired))
				return nil
			})

			Expect(r.GitSync(ctx, true)).To(Succeed())
		})

		It("still deploys Drift when the external secret snapshot is complete", func() {
			f.stack("app", secretService)
			oldDigest := f.projectDigestWithEnv("app", "TOKEN=one")
			f.running(map[string][]api.ContainerSummary{"app": {managedContainer("web", oldDigest)}})
			r = f.reconciler(f.withExternalSecrets)
			pullNothing()
			f.external.EXPECT().FetchAll().Return(map[string]*string{"TOKEN": new("two")}, true, nil)
			f.docker.EXPECT().Up(ctx, named("app")).Return(nil)

			Expect(r.GitSync(ctx, false)).To(Succeed())
		})
	})

	It("redeploys stacks whose encrypted secrets changed", func() {
		r = f.reconciler(f.withEncryptedSecrets)
		f.stack("app", webService)
		f.running(map[string][]api.ContainerSummary{"app": f.upToDate("app")})
		f.git.EXPECT().Pull(ctx).Return(change("stacks/app/secrets.age", gitrepo.ChangeActionCreate), nil)
		f.encrypted.EXPECT().Decrypt(gomock.Any()).Return(nil, nil, nil).Times(2)
		f.encrypted.EXPECT().IsSecretFile(gomock.Any()).DoAndReturn(func(path string) bool { return path != "" }).AnyTimes()
		f.docker.EXPECT().Up(ctx, named("app")).Return(nil)
		Expect(r.GitSync(ctx, false)).To(Succeed())
	})

	It("aborts before deployment when stack secrets cannot be decrypted", func() {
		r = f.reconciler(f.withEncryptedSecrets)
		f.stack("app", webService)
		f.running(nil)
		pullNothing()
		f.encrypted.EXPECT().Decrypt(f.stackRoot).Return(nil, nil, nil)
		f.encrypted.EXPECT().Decrypt(gomock.Any()).Return(nil, nil, errors.New("bad key"))
		Expect(r.GitSync(ctx, false)).To(MatchError(errEncryptedSecrets))
		Expect(r.hasPendingGitSync()).To(BeTrue())
	})

	It("returns prune failures", func() {
		pullNothing()
		f.docker.EXPECT().List(gomock.Any()).Return([]api.Stack{{Name: "old"}}, nil).Times(2)
		f.docker.EXPECT().Ps(gomock.Any(), "old").Return(healthy(), nil).Times(2)
		f.docker.EXPECT().Down(gomock.Any(), "old").Return(errors.New("busy"))
		Expect(r.GitSync(ctx, false)).To(MatchError(ContainSubstring("failed to prune stacks")))
	})
})

var _ = DescribeTable("deploymentOrder",
	func(stacks []string, startupOrder []string, expectedFirst []string) {
		selected := make(map[string]loadedStack)
		for _, name := range stacks {
			selected[name] = loadedStack{}
		}
		order := deploymentOrder(selected, startupOrder)
		Expect(order).To(ConsistOf(stacks))
		Expect(order[:len(expectedFirst)]).To(Equal(expectedFirst))
	},
	Entry("no startup order", []string{"a"}, nil, []string{}),
	Entry("startup order first", []string{"a", "b", "c"}, []string{"c", "a"}, []string{"c", "a"}),
	Entry("unselected startup entries skipped", []string{"a", "b"}, []string{"x", "b"}, []string{"b"}),
	Entry("nothing selected", []string{}, []string{"a"}, []string{}),
)
