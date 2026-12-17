package reconcile

import (
	"context"
	"errors"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/mock/gomock"

	"github.com/veerendra2/composeflux/pkg/dockercompose"
)

var _ = Describe("secret loading", func() {
	var (
		ctx context.Context
		f   *fixture
	)

	BeforeEach(func() {
		ctx = context.Background()
		f = newFixture()
	})

	Describe("loadRootEncryptedSecrets", func() {
		It("returns an empty map without encrypted secrets", func() {
			secrets, files, err := f.reconciler().loadRootEncryptedSecrets(f.stackRoot)
			Expect(err).NotTo(HaveOccurred())
			Expect(secrets).To(BeEmpty())
			Expect(files).To(BeNil())
		})

		It("decrypts stack-root encrypted secrets", func() {
			f.encrypted.EXPECT().Decrypt(f.stackRoot).Return(map[string]*string{"A": new("local")}, []string{"/secrets.age"}, nil)

			secrets, files, err := f.reconciler(f.withEncryptedSecrets).loadRootEncryptedSecrets(f.stackRoot)
			Expect(err).NotTo(HaveOccurred())
			Expect(secrets).To(Equal(map[string]*string{"A": new("local")}))
			Expect(files).To(Equal([]string{"/secrets.age"}))
		})

		It("returns root decryption errors", func() {
			f.encrypted.EXPECT().Decrypt(f.stackRoot).Return(nil, nil, errors.New("bad key"))
			_, _, err := f.reconciler(f.withEncryptedSecrets).loadRootEncryptedSecrets(f.stackRoot)
			Expect(err).To(MatchError(ContainSubstring("failed to decrypt root encrypted secrets")))
		})
	})

	Describe("loadProjectWithSecrets", func() {
		config := func(stack string, env ...string) dockercompose.ComposeConfig {
			cfg, err := buildComposeConfig(filepath.Join(f.stackRoot, stack), env)
			Expect(err).NotTo(HaveOccurred())
			return cfg
		}

		It("interpolates shared and stack secrets and records Compose sources", func() {
			compose := f.stack("app", "services:\n  web:\n    image: ${IMAGE}:${TAG}\n    environment:\n      DOMAIN: ${DOMAIN}\n")
			f.encrypted.EXPECT().Decrypt(filepath.Dir(compose)).Return(map[string]*string{"TAG": new("2")}, []string{"/app/secrets.age"}, nil)

			loaded, err := f.reconciler(f.withEncryptedSecrets).loadProjectWithSecrets(ctx, f.repo, config("app", "DOMAIN=example.com"),
				map[string]*string{"IMAGE": new("nginx"), "TAG": new("1"), "UNSET": nil})
			Expect(err).NotTo(HaveOccurred())
			Expect(loaded.project.Services["web"].Image).To(Equal("nginx:2"))
			Expect(loaded.project.Services["web"].Environment).To(HaveKeyWithValue("DOMAIN", new("example.com")))
			Expect(loaded.project.ComposeFiles).To(Equal([]string{compose}))
			Expect(loaded.encryptedSecretFiles).To(Equal([]string{"/app/secrets.age"}))
			Expect(loaded.encryptedSecretDirs).To(Equal([]string{filepath.Dir(compose)}))
		})

		It("decrypts each included directory once and applies its secrets", func() {
			f.stack("app", "include:\n  - ../shared/a.yml\n  - ../shared/b.yml\n")
			f.write("stacks/shared/a.yml", "services:\n  a:\n    image: ${SHARED_IMAGE}\n")
			f.write("stacks/shared/b.yml", "services:\n  b:\n    image: ${SHARED_IMAGE}\n")
			sharedDir := filepath.Join(f.stackRoot, "shared")
			f.encrypted.EXPECT().Decrypt(filepath.Join(f.stackRoot, "app")).Return(nil, nil, nil)
			f.encrypted.EXPECT().Decrypt(sharedDir).Return(map[string]*string{"SHARED_IMAGE": new("redis")}, []string{"/shared/s.age"}, nil).Times(1)

			loaded, err := f.reconciler(f.withEncryptedSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(loaded.project.Services["a"].Image).To(Equal("redis"))
			Expect(loaded.project.Services["b"].Image).To(Equal("redis"))
			Expect(loaded.encryptedSecretDirs).To(ContainElement(sharedDir))
			Expect(loaded.encryptedSecretFiles).To(Equal([]string{"/shared/s.age"}))
		})

		It("marks stack decryption failures as encrypted secret errors", func() {
			f.stack("app", webService)
			f.encrypted.EXPECT().Decrypt(gomock.Any()).Return(nil, nil, errors.New("bad key"))

			_, err := f.reconciler(f.withEncryptedSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
			Expect(err).To(MatchError(errEncryptedSecrets))
		})

		It("marks included-directory decryption failures as encrypted secret errors", func() {
			f.stack("app", "include:\n  - ../shared/a.yml\n")
			f.write("stacks/shared/a.yml", webService)
			f.encrypted.EXPECT().Decrypt(filepath.Join(f.stackRoot, "app")).Return(nil, nil, nil)
			f.encrypted.EXPECT().Decrypt(filepath.Join(f.stackRoot, "shared")).Return(nil, nil, errors.New("bad key"))

			_, err := f.reconciler(f.withEncryptedSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
			Expect(err).To(MatchError(errEncryptedSecrets))
		})

		Describe("external secrets", func() {
			labeledService := func(paths string) string {
				return "services:\n  web:\n    image: ${IMAGE}\n    labels:\n      " + LabelExternalSecretsPath + ": \"" + paths + "\"\n"
			}

			It("fetches only the labeled paths and applies their values", func() {
				f.stack("app", labeledService("/shared, /app"))
				f.external.EXPECT().FetchPaths([]string{"/shared", "/app"}).Return(map[string]*string{"IMAGE": new("nginx")}, nil)

				loaded, err := f.reconciler(f.withExternalSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).NotTo(HaveOccurred())
				Expect(loaded.project.Services["web"].Image).To(Equal("nginx"))
			})

			It("skips external secrets when the label is absent", func() {
				f.stack("app", webService)

				_, err := f.reconciler(f.withExternalSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).NotTo(HaveOccurred())
			})

			It("skips external secrets when the label is empty", func() {
				f.stack("app", labeledService(""))

				_, err := f.reconciler(f.withExternalSecrets).loadProjectWithSecrets(ctx, f.repo, config("app", "IMAGE=nginx"), nil)
				Expect(err).NotTo(HaveOccurred())
			})

			It("accepts the same label on several services", func() {
				f.stack("app", "services:\n  web:\n    image: nginx\n    labels:\n      "+LabelExternalSecretsPath+": /app\n"+
					"  db:\n    image: postgres\n    labels:\n      "+LabelExternalSecretsPath+": /app\n")
				f.external.EXPECT().FetchPaths([]string{"/app"}).Return(nil, nil)

				_, err := f.reconciler(f.withExternalSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).NotTo(HaveOccurred())
			})

			It("finds the label in included and extended services", func() {
				f.stack("app", "include:\n  - ../shared/db.yml\nservices:\n  web:\n    extends:\n      file: base.yml\n      service: base\n")
				f.write("stacks/shared/db.yml", "services:\n  db:\n    image: postgres\n    labels:\n      "+LabelExternalSecretsPath+": /app\n")
				f.write("stacks/app/base.yml", "services:\n  base:\n    image: nginx\n    labels:\n      - "+LabelExternalSecretsPath+"=/app\n")
				f.external.EXPECT().FetchPaths([]string{"/app"}).Return(nil, nil)

				_, err := f.reconciler(f.withExternalSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).NotTo(HaveOccurred())
			})

			It("interpolates label paths from the Compose environment", func() {
				f.stack("app", labeledService("${SECRET_DIR}"))
				f.external.EXPECT().FetchPaths([]string{"/from-stack"}).Return(nil, nil)

				_, err := f.reconciler(f.withExternalSecrets).loadProjectWithSecrets(ctx, f.repo, config("app", "IMAGE=nginx", "SECRET_DIR=/from-stack"), nil)
				Expect(err).NotTo(HaveOccurred())
			})

			It("rejects conflicting labels across services", func() {
				f.stack("app", "services:\n  web:\n    image: nginx\n    labels:\n      "+LabelExternalSecretsPath+": /a\n"+
					"  db:\n    image: postgres\n    labels:\n      "+LabelExternalSecretsPath+": /b\n")

				_, err := f.reconciler(f.withExternalSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).To(MatchError(ContainSubstring(`conflicting composeflux.external-secrets.path labels: "/a", "/b"`)))
			})

			It("decrypts included directories once across the external secret scan", func() {
				sharedDir := filepath.Join(f.stackRoot, "shared")
				f.stack("app", "include:\n  - ../shared/a.yml\n")
				f.write("stacks/shared/a.yml", "services:\n  a:\n    image: ${SHARED_IMAGE}\n    labels:\n      "+LabelExternalSecretsPath+": /shared\n")
				f.encrypted.EXPECT().Decrypt(filepath.Join(f.stackRoot, "app")).Return(nil, nil, nil)
				f.encrypted.EXPECT().Decrypt(sharedDir).Return(map[string]*string{"SHARED_IMAGE": new("redis")}, nil, nil).Times(1)
				f.external.EXPECT().FetchPaths([]string{"/shared"}).Return(nil, nil)

				loaded, err := f.reconciler(f.withExternalSecrets, f.withEncryptedSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).NotTo(HaveOccurred())
				Expect(loaded.project.Services["a"].Image).To(Equal("redis"))
			})

			It("keeps encrypted secrets above external secrets", func() {
				f.stack("app", "services:\n  web:\n    image: ${IMAGE}:${TAG}\n    labels:\n      "+LabelExternalSecretsPath+": /app\n")
				f.external.EXPECT().FetchPaths([]string{"/app"}).Return(map[string]*string{"IMAGE": new("remote"), "TAG": new("remote")}, nil)
				f.encrypted.EXPECT().Decrypt(filepath.Join(f.stackRoot, "app")).Return(map[string]*string{"IMAGE": new("local")}, nil, nil)

				loaded, err := f.reconciler(f.withExternalSecrets, f.withEncryptedSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).NotTo(HaveOccurred())
				Expect(loaded.project.Services["web"].Image).To(Equal("local:remote"))
			})

			It("returns external fetch errors", func() {
				f.stack("app", labeledService("/app"))
				f.external.EXPECT().FetchPaths([]string{"/app"}).Return(nil, errors.New("unauthorized"))

				_, err := f.reconciler(f.withExternalSecrets).loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).To(MatchError(ContainSubstring("failed to fetch external secrets: unauthorized")))
			})
		})

		DescribeTable("returns load errors",
			func(compose, dotenv, expected string) {
				f.stack("app", compose)
				if dotenv != "" {
					f.write("stacks/app/.env", dotenv)
				}
				_, err := f.reconciler().loadProjectWithSecrets(ctx, f.repo, config("app"), nil)
				Expect(err).To(MatchError(ContainSubstring(expected)))
			},
			Entry("project name differs from the directory", "name: other\n"+webService, "", `compose project name "other" must match stack directory "app"`),
			Entry("invalid Compose project", "services:\n  web:\n    image: ${IMAGE?required}\n", "", "required"),
			Entry("missing include", "include:\n  - missing.yml\n", "", "invalid included compose file path"),
			Entry("malformed .env", webService, "BAD LINE\n", "failed to prepare Compose environment"),
		)

		It("rejects stack directories outside the repository", func() {
			_, err := f.reconciler().loadProjectWithSecrets(ctx, f.repo, dockercompose.ComposeConfig{WorkingDir: "/"}, nil)
			Expect(err).To(MatchError(ContainSubstring("invalid stack directory")))
		})
	})
})
