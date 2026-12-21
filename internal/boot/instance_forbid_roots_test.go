package boot

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestPolicyForbidReadRootsUsesInstanceCredentialPath(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	globalCredential := filepath.Join(globalHome, ".env")
	if err := os.WriteFile(globalCredential, []byte("GLOBAL_SENTINEL=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	instanceCredential := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(instanceCredential, []byte("INSTANCE_SENTINEL=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	root := t.TempDir()
	scoped := &secrets.Policy{CredentialPath: instanceCredential}
	roots := runtimeForbidReadRootsForInstance(cfg, root, "linux", scoped)
	wantInstance := pathComparisonKey(instanceCredential)
	wantGlobal := pathComparisonKey(globalCredential)
	foundInstance, foundGlobal := false, false
	for _, entry := range roots {
		key := pathComparisonKey(entry)
		if key == wantInstance {
			foundInstance = true
		}
		if key == wantGlobal {
			foundGlobal = true
		}
	}
	if !foundInstance {
		t.Fatalf("instance forbid roots %v do not include policy credential %q", roots, instanceCredential)
	}
	if foundGlobal {
		t.Fatalf("instance forbid roots %v include global credential %q", roots, globalCredential)
	}

	unset := &secrets.Policy{}
	roots = runtimeForbidReadRootsForInstance(cfg, root, "linux", unset)
	for _, entry := range roots {
		if pathComparisonKey(entry) == wantGlobal {
			t.Fatalf("policy without credential path read global credential %q: %v", globalCredential, roots)
		}
	}
}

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
