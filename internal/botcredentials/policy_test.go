package botcredentials

import (
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestInstallWithPolicyDoesNotMutateGlobalHostPaths(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bot-channels")
	credential := filepath.Join(dir, "connections.json")
	if secrets.HostSecretPath(credential) {
		t.Fatal("test precondition: path unexpectedly globally protected")
	}
	policy := secrets.NewPolicy(false, false, nil)
	release := InstallWithPolicy(dir, policy)
	defer release()
	if !policy.HostSecretPath(credential) {
		t.Fatal("instance policy did not protect the installed bot namespace")
	}
	if secrets.HostSecretPath(credential) {
		t.Fatal("InstallWithPolicy mutated the process-wide host secret path registry")
	}
}
