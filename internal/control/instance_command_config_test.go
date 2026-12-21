package control

import (
	"os"
	"path/filepath"
	"reflect"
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
	globalCfg.Plugins = []config.PluginEntry{{Name: "global-mcp", Type: "http", URL: "http://127.0.0.1:4/mcp"}}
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
	const expandKey = "WP04_CONTROL_EXPAND_URL"
	t.Setenv(expandKey, "host-sentinel.example")
	instanceCfg.Plugins = []config.PluginEntry{{Name: "instance-mcp", Type: "http", URL: "https://${WP04_CONTROL_EXPAND_URL}/mcp"}}
	if err := instanceCfg.SaveTo(paths.ConfigPath); err != nil {
		t.Fatalf("write instance config: %v", err)
	}
	workspace := t.TempDir()
	projectCfg := config.Default()
	projectCfg.DefaultModel = "instance/instance-model"
	projectCfg.Providers = instanceCfg.Providers
	if err := projectCfg.SaveTo(filepath.Join(workspace, "deepzora.toml")); err != nil {
		t.Fatalf("write project config: %v", err)
	}
	c := newOwnedTestController(t, Options{
		Paths: paths, WorkspaceRoot: workspace, ModelRef: "instance/instance-model",
		ExpansionLookup: func(name string) string {
			if name == expandKey {
				return "injected.example"
			}
			return ""
		},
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
	if c.ImageInputEnabled() {
		t.Fatal("instance controller without a frozen image snapshot loaded workspace/global config")
	}
	if names := c.ConfiguredMCPNames(); !reflect.DeepEqual(names, []string{"instance-mcp"}) {
		t.Fatalf("ConfiguredMCPNames = %v, want instance-mcp from instance config", names)
	}
	entry, err := c.configuredMCPServer("instance-mcp")
	if err != nil {
		t.Fatalf("configuredMCPServer: %v", err)
	}
	if got := entry.ExpandedPlugin().URL; got != "https://injected.example/mcp" {
		t.Fatalf("instance config reload expansion = %q, want injected lookup URL", got)
	}
	if names := c.DisconnectedMCPNames(); !reflect.DeepEqual(names, []string{"instance-mcp"}) {
		t.Fatalf("DisconnectedMCPNames = %v, want instance-mcp from instance config", names)
	}
	if _, err := c.AddMCPServer(config.PluginEntry{Name: "new", Type: "http", URL: "http://127.0.0.1:6"}); err == nil {
		t.Fatal("AddMCPServer succeeded on an embedded instance")
	}
	if _, err := c.RemoveMCPServer("instance-mcp"); err == nil {
		t.Fatal("RemoveMCPServer succeeded on an embedded instance")
	}
	if _, _, _, _, _, _, err := c.ImportMCPEntries(nil); err == nil {
		t.Fatal("ImportMCPEntries succeeded on an embedded instance")
	}
	if _, leaked := os.LookupEnv(secretKey); leaked {
		t.Fatalf("instance command path loaded global credential %s into process env", secretKey)
	}
}
