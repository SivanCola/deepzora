package boot

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
)

func TestInstanceBootResolvesProviderCredentialsFromInstanceEnvOnly(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	const key = "DEEPZORA_CONNECTION_WP04_BOOT_INSTANCE_CRED"
	globalCreds := config.UserCredentialsPath()
	if err := os.MkdirAll(filepath.Dir(globalCreds), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(globalCreds, []byte(key+"=global-sentinel\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	instanceHome := t.TempDir()
	paths := config.NewInstancePaths(instanceHome)
	cfg := config.Default()
	cfg.DefaultModel = "instance/instance-model"
	cfg.Providers = []config.ProviderEntry{{
		Name: "instance", Kind: "openai", Model: "instance-model", Models: []string{"instance-model"},
		BaseURL: "https://api.openai.com/v1", APIKeyEnv: key,
	}}
	if err := cfg.SaveTo(paths.ConfigPath); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	build := func() *BuildResult {
		res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
			Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace, Sink: event.Discard,
		}))
		if err != nil {
			t.Fatalf("instance BuildRuntime: %v", err)
		}
		return res
	}
	res := build()
	if auth := res.Controller.AuthenticationState(); auth.Ready() {
		res.Controller.Close()
		t.Fatal("instance boot resolved provider credential from global .env")
	}
	res.Controller.Close()

	if err := os.WriteFile(paths.CredentialsPath, []byte(key+"=instance-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res2 := build()
	defer res2.Controller.Close()
	if auth := res2.Controller.AuthenticationState(); !auth.Ready() {
		t.Fatalf("instance boot did not resolve instance .env credential: %+v", auth)
	}
}
