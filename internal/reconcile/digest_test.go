package reconcile

import (
	"context"
	"os"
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

	It("changes when a valueless build argument resolves from shared secrets", func() {
		f.stack("app", "services:\n  web:\n    build:\n      context: .\n      args: [TOKEN]\n")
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

	It("changes when a referenced top-level network changes", func() {
		f.stack("app", "services:\n  web:\n    image: nginx\n    networks: [ext]\nnetworks:\n  ext:\n    name: ${NETWORK}\n    external: true\n")
		Expect(digest(load("NETWORK=one"))).NotTo(Equal(digest(load("NETWORK=two"))))
	})

	It("changes when a referenced top-level volume changes", func() {
		f.stack("app", "services:\n  web:\n    image: nginx\n    volumes:\n      - data:/data\nvolumes:\n  data:\n    name: ${VOLUME}\n")
		Expect(digest(load("VOLUME=one"))).NotTo(Equal(digest(load("VOLUME=two"))))
	})

	It("changes when a referenced secret's resolved content changes", func() {
		f.stack("app", "services:\n  web:\n    image: nginx\n    secrets: [token]\nsecrets:\n  token:\n    environment: TOKEN\n")
		Expect(digest(load("TOKEN=one"))).NotTo(Equal(digest(load("TOKEN=two"))))
	})

	It("changes when a referenced config's resolved content changes", func() {
		f.stack("app", "services:\n  web:\n    image: nginx\n    configs: [settings]\nconfigs:\n  settings:\n    environment: SETTINGS\n")
		Expect(digest(load("SETTINGS=one"))).NotTo(Equal(digest(load("SETTINGS=two"))))
	})

	It("changes when a build secret's resolved content changes", func() {
		f.stack("app", "services:\n  web:\n    build:\n      context: .\n      secrets: [token]\nsecrets:\n  token:\n    environment: TOKEN\n")
		Expect(digest(load("TOKEN=one"))).NotTo(Equal(digest(load("TOKEN=two"))))
	})

	It("changes when a referenced file-backed secret changes", func() {
		f.write("stacks/app/token.txt", "one")
		f.stack("app", "services:\n  web:\n    image: nginx\n    secrets: [token]\nsecrets:\n  token:\n    file: token.txt\n")
		first := digest(load())
		f.write("stacks/app/token.txt", "two")
		Expect(digest(load())).NotTo(Equal(first))
	})

	It("changes when a referenced file-backed config changes", func() {
		f.write("stacks/app/settings.txt", "one")
		f.stack("app", "services:\n  web:\n    image: nginx\n    configs: [settings]\nconfigs:\n  settings:\n    file: settings.txt\n")
		first := digest(load())
		f.write("stacks/app/settings.txt", "two")
		Expect(digest(load())).NotTo(Equal(first))
	})

	It("resolves relative file-backed secret paths against the project working directory", func() {
		f.write("stacks/app/token.txt", "one")
		f.stack("app", "services:\n  web:\n    image: nginx\n    secrets: [token]\nsecrets:\n  token:\n    file: token.txt\n")
		project := load()
		secret := project.Secrets["token"]
		secret.File = "token.txt"
		project.Secrets["token"] = secret
		project.WorkingDir = filepath.Join(f.stackRoot, "app")
		first := digest(project)
		f.write("stacks/app/token.txt", "two")
		Expect(digest(project)).NotTo(Equal(first))
	})

	It("ignores unreferenced file-backed resources", func() {
		f.write("stacks/app/unused.txt", "one")
		f.stack("app", "services:\n  web:\n    image: nginx\nsecrets:\n  unused:\n    file: unused.txt\n")
		first := digest(load())
		f.write("stacks/app/unused.txt", "two")
		Expect(digest(load())).To(Equal(first))
	})

	It("falls back to the path when a referenced file-backed secret cannot be read", func() {
		f.write("stacks/app/token.txt", "one")
		f.stack("app", "services:\n  web:\n    image: nginx\n    secrets: [token]\nsecrets:\n  token:\n    file: token.txt\n")
		project := load()
		Expect(os.Remove(filepath.Join(f.stackRoot, "app", "token.txt"))).To(Succeed())
		first := digest(project)
		secret := project.Secrets["token"]
		secret.File = "other.txt"
		project.Secrets["token"] = secret
		Expect(digest(project)).NotTo(Equal(first))
	})

	It("falls back to the path when a referenced file-backed config cannot be read", func() {
		f.write("stacks/app/settings.txt", "one")
		f.stack("app", "services:\n  web:\n    image: nginx\n    configs: [settings]\nconfigs:\n  settings:\n    file: settings.txt\n")
		project := load()
		Expect(os.Remove(filepath.Join(f.stackRoot, "app", "settings.txt"))).To(Succeed())
		first := digest(project)
		config := project.Configs["settings"]
		config.File = "other.txt"
		project.Configs["settings"] = config
		Expect(digest(project)).NotTo(Equal(first))
	})

	It("ignores unreferenced top-level resources", func() {
		f.stack("app", "services:\n  web:\n    image: nginx\nnetworks:\n  unused:\n    name: ${NETWORK}\nsecrets:\n  unused:\n    environment: UNUSED\n")
		Expect(digest(load("NETWORK=one", "UNUSED=one"))).To(Equal(digest(load("NETWORK=two", "UNUSED=two"))))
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

var _ = Describe("built digest cache", func() {
	var f *fixture

	BeforeEach(func() {
		f = newFixture()
		f.stack("built", "services:\n  web:\n    build: .\n")
	})

	It("refreshes the cache from observed containers", func() {
		r := f.reconciler()
		project := f.loadStack("built")
		r.recordBuiltDigest("built", "cached")
		info := StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "observed"}}}
		r.seedBuiltDigest(info, project, nil)
		Expect(r.builtDigest("built")).To(Equal("observed"))
	})

	It("preserves a pending retry's built digest", func() {
		r := f.reconciler()
		project := f.loadStack("built")
		r.recordBuiltDigest("built", "cached")
		info := StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: "observed"}}}
		r.seedBuiltDigest(info, project, map[string]retryStack{"built": {builtDigest: "pending"}})
		Expect(r.builtDigest("built")).To(Equal("cached"))
	})

	It("clears the cache when observed containers have no consistent digest", func() {
		r := f.reconciler()
		project := f.loadStack("built")
		r.recordBuiltDigest("built", "cached")
		r.seedBuiltDigest(StackInfo{Containers: []ContainerInfo{{Service: "web", ConfigHash: ""}}}, project, nil)
		Expect(r.builtDigest("built")).To(BeEmpty())
	})
})
