package reconcile

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"

	"github.com/veerendra2/composeflux/pkg/gitrepo"
)

var _ = Describe("Run", func() {
	const tick = 10 * time.Millisecond

	var f *fixture

	// start runs the reconciler until the spec ends and returns its result channel.
	start := func(r *Reconciler) <-chan error {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			done <- r.Run(ctx)
		}()
		DeferCleanup(func() {
			cancel()
			Eventually(done).Should(Receive(BeNil()))
		})
		return done
	}

	signal := func(ch chan struct{}) {
		select {
		case ch <- struct{}{}:
		default:
		}
	}

	BeforeEach(func() {
		f = newFixture()
		f.stack("app", webService)
	})

	It("keeps running after a failed initial sync and retries it on the next Git tick", func() {
		f.running(map[string][]api.ContainerSummary{"app": f.upToDate("app")})
		r := f.reconciler(func(r *Reconciler) { r.gitPollInterval = tick })
		retried := make(chan struct{}, 1)
		f.git.EXPECT().Pull(gomock.Any()).Return(nil, errors.New("network down"))
		f.git.EXPECT().Pull(gomock.Any()).DoAndReturn(func(context.Context) ([]gitrepo.FileChange, error) {
			signal(retried)
			return nil, nil
		})
		f.git.EXPECT().HasUpdates(gomock.Any()).Return(false, "", "", nil).AnyTimes()

		done := start(r)
		Eventually(retried).Should(Receive())
		Eventually(r.hasPendingGitSync).Should(BeFalse())
		Expect(done).NotTo(Receive())
	})

	It("retries a failed initial stack deployment on the next pending retry", func() {
		f.write("stacks/stack.yml", "startup_order: [app, other]\n")
		f.stack("other", webService)
		var listCalls atomic.Int32
		f.docker.EXPECT().List(gomock.Any()).DoAndReturn(func(context.Context) ([]api.Stack, error) {
			if listCalls.Add(1) == 1 {
				return nil, nil
			}
			return []api.Stack{{Name: "app"}, {Name: "other"}}, nil
		}).AnyTimes()
		f.docker.EXPECT().Ps(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, name string) ([]api.ContainerSummary, error) {
			return f.upToDate(name), nil
		}).AnyTimes()
		r := f.reconciler(func(r *Reconciler) { r.gitPollInterval = tick })
		deployed := make(chan struct{}, 1)
		f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil).Times(2)
		f.git.EXPECT().HasUpdates(gomock.Any()).Return(false, "", "", nil).AnyTimes()
		gomock.InOrder(
			f.docker.EXPECT().Build(gomock.Any(), named("app")).Return(nil),
			f.docker.EXPECT().Up(gomock.Any(), named("app")).Return(errors.New("port in use")),
			f.docker.EXPECT().Build(gomock.Any(), named("other")).Return(nil),
			f.docker.EXPECT().Up(gomock.Any(), named("other")).Return(nil),
			f.docker.EXPECT().Up(gomock.Any(), named("app")).DoAndReturn(func(context.Context, *types.Project) error {
				signal(deployed)
				return nil
			}),
		)

		done := start(r)
		Eventually(deployed).Should(Receive())
		Eventually(r.hasPendingGitSync).Should(BeFalse())
		Expect(done).NotTo(Receive())
	})

	It("still runs health reconciliation and pruning after a failed initial sync", func() {
		r := f.reconciler(func(r *Reconciler) {
			r.gitPollInterval = time.Hour
			r.healthReconcileInterval = tick
			r.resourcePruneInterval = tick
		})
		healthChecked := make(chan struct{}, 1)
		pruned := make(chan struct{}, 1)
		f.git.EXPECT().Pull(gomock.Any()).Return(nil, errors.New("network down"))
		f.docker.EXPECT().List(gomock.Any()).DoAndReturn(func(context.Context) ([]api.Stack, error) {
			signal(healthChecked)
			return nil, nil
		}).MinTimes(1)
		f.docker.EXPECT().Prune(gomock.Any()).Do(func(context.Context) { signal(pruned) }).MinTimes(1)

		done := start(r)
		Eventually(healthChecked).Should(Receive())
		Eventually(pruned).Should(Receive())
		Expect(done).NotTo(Receive())
	})

	It("deploys a drifted stack on startup", func() {
		f.running(map[string][]api.ContainerSummary{"app": {managedContainer("web", "stale")}})
		r := f.reconciler(func(r *Reconciler) { r.gitPollInterval = time.Hour })
		deployed := make(chan struct{}, 1)
		f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil)
		f.docker.EXPECT().Up(gomock.Any(), named("app")).DoAndReturn(func(context.Context, *types.Project) error {
			signal(deployed)
			return nil
		})

		start(r)
		Eventually(deployed).Should(Receive())
	})

	It("skips matching stacks on startup", func() {
		f.running(map[string][]api.ContainerSummary{"app": f.upToDate("app")})
		r := f.reconciler(func(r *Reconciler) { r.gitPollInterval = tick })
		checked := make(chan struct{}, 1)
		f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil)
		f.git.EXPECT().HasUpdates(gomock.Any()).DoAndReturn(func(context.Context) (bool, string, string, error) {
			signal(checked)
			return false, "", "", nil
		}).AnyTimes()

		start(r)
		Eventually(checked).Should(Receive())
	})

	It("syncs when Git has updates and retries pending syncs without fetching", func() {
		f.running(map[string][]api.ContainerSummary{"app": f.upToDate("app")})
		r := f.reconciler(func(r *Reconciler) { r.gitPollInterval = tick })
		deployed := make(chan struct{}, 1)
		gomock.InOrder(
			f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil),
			f.git.EXPECT().HasUpdates(gomock.Any()).Return(false, "", "", errors.New("fetch failed")),
			f.git.EXPECT().HasUpdates(gomock.Any()).Return(true, "remote", "local", nil),
			f.git.EXPECT().Pull(gomock.Any()).Return([]gitrepo.FileChange{{Path: "stacks/app/compose.yml", Action: gitrepo.ChangeActionUpdate}}, nil),
			f.docker.EXPECT().Up(gomock.Any(), named("app")).Return(errors.New("port in use")),
			f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil),
			f.docker.EXPECT().Up(gomock.Any(), named("app")).DoAndReturn(func(context.Context, *types.Project) error {
				signal(deployed)
				return nil
			}),
			f.git.EXPECT().HasUpdates(gomock.Any()).Return(false, "local", "local", nil).AnyTimes(),
		)

		start(r)
		Eventually(deployed).Should(Receive())
	})

	It("runs health reconciliation and resource pruning on their intervals", func() {
		f.running(map[string][]api.ContainerSummary{"app": f.upToDate("app")})
		r := f.reconciler(func(r *Reconciler) {
			r.gitPollInterval = time.Hour
			r.healthReconcileInterval = tick
			r.resourcePruneInterval = tick
		})
		pruned := make(chan struct{}, 1)
		f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil)
		f.docker.EXPECT().Prune(gomock.Any()).Do(func(context.Context) { signal(pruned) }).MinTimes(1)

		start(r)
		Eventually(pruned).Should(Receive())
	})

	It("keeps running when periodic health and prune passes fail", func() {
		r := f.reconciler(func(r *Reconciler) {
			r.gitPollInterval = time.Hour
			r.healthReconcileInterval = tick
			r.resourcePruneInterval = tick
		})
		var failures atomic.Int32
		f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil)
		f.docker.EXPECT().Ps(gomock.Any(), "app").Return(f.upToDate("app"), nil)
		f.docker.EXPECT().Prune(gomock.Any()).DoAndReturn(func(context.Context) error {
			failures.Add(1)
			return errors.New("prune failed")
		}).MinTimes(1)
		gomock.InOrder(
			// The initial sync lists stacks for state and pruning.
			f.docker.EXPECT().List(gomock.Any()).Return([]api.Stack{{Name: "app"}}, nil).Times(2),
			f.docker.EXPECT().List(gomock.Any()).DoAndReturn(func(context.Context) ([]api.Stack, error) {
				failures.Add(1)
				return nil, errors.New("daemon down")
			}).MinTimes(1),
		)

		done := start(r)
		Eventually(failures.Load).Should(BeNumerically(">=", 4))
		Expect(done).NotTo(Receive())
	})

	It("runs image updates on the cron schedule and survives failed checks", func() {
		f.running(map[string][]api.ContainerSummary{"app": f.upToDate("app")})
		r := f.reconciler(f.withExternalSecrets, func(r *Reconciler) {
			r.gitPollInterval = time.Hour
			r.imageUpdateSchedule = "@every 1s"
		})
		checked := make(chan struct{}, 1)
		f.git.EXPECT().Pull(gomock.Any()).Return(nil, nil)
		gomock.InOrder(
			f.external.EXPECT().FetchAll().Return(nil, true, nil),
			f.external.EXPECT().FetchAll().Return(nil, false, errors.New("unauthorized")),
			f.external.EXPECT().FetchAll().Return(nil, true, nil).AnyTimes(),
		)
		f.docker.EXPECT().HasImageUpdates(gomock.Any(), named("app")).DoAndReturn(
			func(context.Context, *types.Project) (bool, error) {
				signal(checked)
				return false, nil
			}).MinTimes(1)

		start(r)
		Eventually(checked, 5*time.Second).Should(Receive())
	})
})
