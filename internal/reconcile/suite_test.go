package reconcile

//go:generate go tool mockgen -destination=mock_dockercompose_test.go -package=reconcile -mock_names=Client=MockDockerClient github.com/veerendra2/composeflux/pkg/dockercompose Client
//go:generate go tool mockgen -destination=mock_gitrepo_test.go -package=reconcile -mock_names=Client=MockGitClient github.com/veerendra2/composeflux/pkg/gitrepo Client
//go:generate go tool mockgen -destination=mock_encryptedsecrets_test.go -package=reconcile -mock_names=Client=MockEncryptedSecretsClient github.com/veerendra2/composeflux/pkg/encryptedsecrets Client
//go:generate go tool mockgen -destination=mock_externalsecrets_test.go -package=reconcile -mock_names=Client=MockExternalSecretsClient github.com/veerendra2/composeflux/pkg/externalsecrets Client

import (
	"io"
	"log/slog"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestReconcile(t *testing.T) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	RegisterFailHandler(Fail)
	RunSpecs(t, "Reconcile Suite")
}
