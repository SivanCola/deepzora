package control

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestInstanceControllerReadsBootConfigSnapshot(t *testing.T) {
	instanceHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", instanceHome)
	paths := config.NewInstancePaths(instanceHome)
	disk := config.Default()
	disk.DefaultModel = "disk/disk-model"
	disk.Providers = []config.ProviderEntry{{Name: "disk", Kind: "openai", Model: "disk-model", Models: []string{"disk-model"}, BaseURL: "http://127.0.0.1:2/v1"}}
	disk.Plugins = []config.PluginEntry{{Name: "disk-mcp", Type: "http", URL: "http://127.0.0.1:3/mcp"}}
	if err := disk.SaveTo(paths.ConfigPath); err != nil {
		t.Fatalf("write disk config: %v", err)
	}
	snapshot := config.Default()
	snapshot.DefaultModel = "snapshot/snapshot-model"
	snapshot.Providers = []config.ProviderEntry{{Name: "snapshot", Kind: "openai", Model: "snapshot-model", Models: []string{"snapshot-model"}, BaseURL: "http://127.0.0.1:4/v1"}}
	snapshot.Plugins = []config.PluginEntry{{Name: "snapshot-mcp", Type: "http", URL: "http://127.0.0.1:5/mcp"}}
	c := newOwnedTestController(t, Options{
		Paths: paths, ConfigSnapshot: snapshot, WorkspaceRoot: t.TempDir(), ModelRef: "snapshot/snapshot-model",
	})
	listed := c.modelListText()
	if !strings.Contains(listed, "snapshot/snapshot-model") || strings.Contains(listed, "disk/disk-model") {
		t.Fatalf("modelListText = %q, want boot snapshot provider only", listed)
	}
	if names := c.ConfiguredMCPNames(); !reflect.DeepEqual(names, []string{"snapshot-mcp"}) {
		t.Fatalf("ConfiguredMCPNames = %v, want snapshot-mcp from boot snapshot", names)
	}
	if names := c.DisconnectedMCPNames(); !reflect.DeepEqual(names, []string{"snapshot-mcp"}) {
		t.Fatalf("DisconnectedMCPNames = %v, want snapshot-mcp from boot snapshot", names)
	}
}
