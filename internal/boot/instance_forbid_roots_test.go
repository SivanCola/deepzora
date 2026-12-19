package boot

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestInstanceForbidReadRootsIgnoresGlobalHostSecretPaths(t *testing.T) {
	globalSentinel := t.TempDir()
	if err := os.WriteFile(filepath.Join(globalSentinel, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets.RegisterHostSecretPath(globalSentinel)
	policy := &secrets.Policy{}
	cfg := config.Default()
	roots := runtimeForbidReadRootsForInstanceWithCredential(cfg, t.TempDir(), "linux", policy, "")
	for _, root := range roots {
		if root == globalSentinel {
			t.Fatalf("instance forbid roots consulted global host secret path: %v", roots)
		}
	}
}
