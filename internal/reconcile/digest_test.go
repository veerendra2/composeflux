package reconcile

import (
	"context"
	"path/filepath"

	"github.com/compose-spec/compose-go/v2/types"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("configDigest", func() {
	var f *fixture

	BeforeEach(func() {
		f = newFixture()
	})

	load := func(env ...string) *types.Project {
		cfg, err := buildComposeConfig(filepath.Join(f.stackRoot, "app"), env)
		Expect(err).NotTo(HaveOccurred())
		project, err := loadProject(context.Background(), cfg)
		Expect(err).NotTo(HaveOccurred())
		return project
	}

	digest := func(project *types.Project) string {
		value, err := configDigest(project)
		Expect(err).NotTo(HaveOccurred())
		return value
	}

	It("is stable across project reloads", func() {
		f.stack("app", webService)
		Expect(digest(load())).To(Equal(digest(load())))
	})

	It("changes when rendered service configuration changes", func() {
		f.stack("app", "services:\n  web:\n    image: ${IMAGE}\n    environment:\n      DOMAIN: ${DOMAIN}\n")
		Expect(digest(load("IMAGE=nginx", "DOMAIN=one"))).NotTo(Equal(digest(load("IMAGE=nginx", "DOMAIN=two"))))
	})

	It("changes when build configuration changes", func() {
		f.stack("app", "services:\n  web:\n    build:\n      context: .\n      args:\n        VERSION: \"${VERSION}\"\n")
		Expect(digest(load("VERSION=1"))).NotTo(Equal(digest(load("VERSION=2"))))
	})

	It("changes when shared secrets change rendered configuration", func() {
		f.stack("app", "services:\n  web:\n    image: nginx\n    environment:\n      TOKEN: ${TOKEN}\n")
		r := f.reconciler()
		cfg, err := buildComposeConfig(filepath.Join(f.stackRoot, "app"), nil)
		Expect(err).NotTo(HaveOccurred())
		loadWith := func(value string) *types.Project {
			loaded, err := r.loadProjectWithSecrets(context.Background(), f.repo, cfg, map[string]*string{"TOKEN": new(value)})
			Expect(err).NotTo(HaveOccurred())
			return loaded.project
		}
		Expect(digest(loadWith("one"))).NotTo(Equal(digest(loadWith("two"))))
	})

	It("ignores ComposeFlux-injected labels", func() {
		f.stack("app", webService)
		project := load()
		before := digest(project)
		service := project.Services["web"]
		service.Labels = types.Labels{
			LabelManaged:    ValueTrue,
			LabelAppVersion: "v1",
			LabelDeployedAt: "2026-01-01T00:00:00Z",
			LabelConfigHash: "stale",
		}
		project.Services["web"] = service
		Expect(digest(project)).To(Equal(before))
	})
})
