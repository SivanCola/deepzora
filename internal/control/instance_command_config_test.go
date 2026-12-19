package control

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestInstanceCommandConfigAndImageRoutesIgnoreGlobalConfig(t *testing.T) {
	globalHome := t.TempDir()
	instanceHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	const secretKey = "WP04_CONTROL_SENTINEL_KEY"
	os.Unsetenv(secretKey)
	t.Cleanup(func() { os.Unsetenv(secretKey) })

	globalCfg := config.Default()
	globalCfg.DefaultModel = "global-sentinel/g"
	globalCfg.Providers = []config.ProviderEntry{{
		Name: "global-sentinel", Kind: "openai", Model: "g", Models: []string{"g"},
		BaseURL: "http://127.0.0.1:2/v1", APIKeyEnv: secretKey,
	}}
	if err := globalCfg.SaveTo(filepath.Join(globalHome, "config.toml")); err != nil {
		t.Fatalf("write global config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(globalHome, ".env"), []byte(secretKey+"=global-secret\n"), 0o600); err != nil {
		t.Fatalf("write global .env: %v", err)
	}
	paths := config.NewInstancePaths(instanceHome)
	instanceCfg := config.Default()
	instanceCfg.DefaultModel = "instance/instance-model"
	instanceCfg.Providers = []config.ProviderEntry{{
		Name: "instance", Kind: "openai", Model: "instance-model", Models: []string{"instance-model"},
		BaseURL: "http://127.0.0.1:3/v1",
	}}
	if err := instanceCfg.SaveTo(paths.ConfigPath); err != nil {
		t.Fatalf("write instance config: %v", err)
	}
	c := newOwnedTestController(t, Options{
		Paths: paths, WorkspaceRoot: t.TempDir(), ModelRef: "instance/instance-model",
	})
	listed := c.modelListText()
	if !strings.Contains(listed, "instance/instance-model") {
		t.Fatalf("modelListText = %q, want instance model", listed)
	}
	if strings.Contains(listed, "global-sentinel") {
		t.Fatalf("modelListText read global config: %q", listed)
	}
	if _, err := c.imageRequestRoute("instance/instance-model"); err == nil {
		t.Fatal("instance image route fallback succeeded without a boot snapshot")
	}
	if _, leaked := os.LookupEnv(secretKey); leaked {
		t.Fatalf("instance command path loaded global credential %s into process env", secretKey)
	}
}
