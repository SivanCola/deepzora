package boot

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestInstanceRuntimeConfigFingerprintUsesInstanceCredentialNames(t *testing.T) {
	globalHome := t.TempDir()
	instanceHome := t.TempDir()
	workspace := robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	paths := config.NewInstancePaths(instanceHome)
	if err := os.MkdirAll(instanceHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.CredentialsPath, []byte("INSTANCE_FIRST_API_KEY=one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalHome, ".env"), []byte("GLOBAL_FIRST_API_KEY=one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := instanceLifecycleConfig("openai")
	opts := Options{Paths: paths, WorkspaceRoot: workspace}
	first := runtimeConfigFingerprintForOptions(cfg, opts, workspace)
	if first == "" {
		t.Fatal("instance runtime config fingerprint is empty")
	}
	if err := os.WriteFile(filepath.Join(globalHome, ".env"), []byte("GLOBAL_FIRST_API_KEY=one\nGLOBAL_ADDED_API_KEY=two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if afterGlobal := runtimeConfigFingerprintForOptions(cfg, opts, workspace); afterGlobal != first {
		t.Fatal("global .env credentials changed the instance runtime config fingerprint")
	}
	if err := os.WriteFile(paths.CredentialsPath, []byte("INSTANCE_FIRST_API_KEY=one\nINSTANCE_ADDED_API_KEY=two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if afterInstance := runtimeConfigFingerprintForOptions(cfg, opts, workspace); afterInstance == first {
		t.Fatal("instance .env credentials did not change the instance runtime config fingerprint")
	}
}
