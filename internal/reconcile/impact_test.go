package reconcile

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/veerendra2/composeflux/pkg/gitrepo"
)

var _ = Describe("decideChangeImpact", func() {
	deps := stackDependencies{filePaths: []string{"/repo/app/web.env"}}
	envChange := map[string]gitrepo.ChangeAction{"/repo/app/web.env": gitrepo.ChangeActionUpdate}
	healthy := stackState{exists: true, healthy: true}

	DescribeTable("picks deploy, build and reason",
		func(state stackState, changes map[string]gitrepo.ChangeAction, deploy, build bool, reason string) {
			impact := decideChangeImpact(state, changes, deps)
			Expect(impact.deploy).To(Equal(deploy))
			Expect(impact.build).To(Equal(build))
			Expect(impact.reason).To(Equal(reason))
		},
		Entry("healthy stack without changes", healthy, nil, false, false, reasonChanged),
		Entry("healthy stack with unrelated changes", healthy, map[string]gitrepo.ChangeAction{"/repo/other": gitrepo.ChangeActionUpdate}, false, false, reasonChanged),
		Entry("healthy stack with dependency change", healthy, envChange, true, false, reasonChanged),
		Entry("new stack", stackState{}, nil, true, true, reasonNew),
		Entry("unhealthy stack", stackState{exists: true}, nil, true, true, reasonUnhealthy),
		Entry("force sync", stackState{exists: true, healthy: true, force: true}, nil, true, true, reasonForce),
		Entry("retry without rebuild", stackState{exists: true, healthy: true, retry: true}, nil, true, false, reasonRetry),
		Entry("retry with rebuild", stackState{exists: true, healthy: true, retry: true, retryBuild: true}, nil, true, true, reasonRetry),
		Entry("retry wins over new", stackState{retry: true}, nil, true, false, reasonRetry),
		Entry("retry with force rebuilds", stackState{exists: true, healthy: true, retry: true, force: true}, nil, true, true, reasonRetry),
		Entry("new wins over force", stackState{force: true}, nil, true, true, reasonNew),
		Entry("drifted stack", stackState{exists: true, healthy: true, drifted: true}, nil, true, false, reasonDrifted),
		Entry("drifted stack that builds images", stackState{exists: true, healthy: true, drifted: true, buildsImages: true}, nil, true, true, reasonDrifted),
		Entry("drifted stack with unrelated changes", stackState{exists: true, healthy: true, drifted: true}, map[string]gitrepo.ChangeAction{"/repo/other": gitrepo.ChangeActionUpdate}, true, false, reasonDrifted),
		Entry("Git change wins over drift", stackState{exists: true, healthy: true, drifted: true, buildsImages: true}, envChange, true, false, reasonChanged),
		Entry("retry wins over drift", stackState{exists: true, healthy: true, retry: true, drifted: true, buildsImages: true}, nil, true, false, reasonRetry),
		Entry("new wins over drift", stackState{drifted: true, buildsImages: true}, nil, true, true, reasonNew),
		Entry("unhealthy wins over drift", stackState{exists: true, drifted: true, buildsImages: true}, nil, true, true, reasonUnhealthy),
		Entry("force wins over drift", stackState{exists: true, healthy: true, force: true, drifted: true}, nil, true, true, reasonForce),
	)

	It("returns matches only when Git changes add to the decision", func() {
		Expect(decideChangeImpact(healthy, envChange, deps).matches).To(HaveLen(1))
		Expect(decideChangeImpact(stackState{}, envChange, deps).matches).To(BeEmpty())
	})

	It("lets Git changes keep a retried stack deployed", func() {
		impact := decideChangeImpact(stackState{exists: true, healthy: true, retry: true}, envChange, deps)
		Expect(impact.deploy).To(BeTrue())
		Expect(impact.matches).To(HaveLen(1))
	})
})
