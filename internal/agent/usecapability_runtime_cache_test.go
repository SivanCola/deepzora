package agent

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/tool"
)

func TestMCPCapabilityRuntimeUpsertServerUsesHostCacheDir(t *testing.T) {
	t.Setenv("DEEPZORA_CACHE_HOME", t.TempDir())
	instanceDir := t.TempDir()
	spec := plugin.Spec{Name: "scoped", Type: "stdio", Command: "scoped-mcp"}
	if err := plugin.SaveCachedSchemaForProfileAt(instanceDir, plugin.HostProfileCore, spec.Name, plugin.CachedSchema{
		CacheKey: plugin.SchemaCacheKey(spec),
		Tools:    []plugin.CachedTool{{Name: "instance_tool", Description: "instance cached"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := plugin.SaveCachedSchemaForProfile(plugin.HostProfileCore, spec.Name, plugin.CachedSchema{
		CacheKey: plugin.SchemaCacheKey(spec),
		Tools:    []plugin.CachedTool{{Name: "global_tool", Description: "global cached"}},
	}); err != nil {
		t.Fatal(err)
	}
	host := plugin.NewHostWithProfileAndCacheDir(plugin.HostProfileCore, instanceDir)
	defer host.Close()
	runtime := NewMCPCapabilityRuntime(context.Background(), host, nil, tool.NewRegistry(), nil)
	entry := config.PluginEntry{Name: "scoped", Type: "stdio", Command: "scoped-mcp", Source: config.MCPSourceUserConfig}
	runtime.UpsertServer(entry, spec, true)
	_, cached, keyOK, _ := runtime.CatalogState()
	tools := cached["scoped"]
	if len(tools) != 1 || tools[0].Name != "instance_tool" || !keyOK["scoped"] {
		t.Fatalf("upserted cached tools = %v keyOK=%v, want instance cache only", tools, keyOK["scoped"])
	}
}
