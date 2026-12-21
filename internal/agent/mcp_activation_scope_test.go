package agent

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/tool"
)

func TestMCPCapabilityRuntimeUsesInjectedActivationStore(t *testing.T) {
	globalHome := t.TempDir()
	instanceHome := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	entry := config.PluginEntry{
		Name: "project-scope", Type: "http", URL: "http://127.0.0.1:1/mcp",
		Source: config.MCPSourceProjectConfig,
	}
	if err := config.NewMCPActivationStore(globalHome).SetServerEnabled(entry, workspace, true); err != nil {
		t.Fatalf("seed global activation: %v", err)
	}
	runtime := NewMCPCapabilityRuntime(context.Background(), nil, nil, tool.NewRegistry(), nil)
	runtime.SetActivationStore(config.NewMCPActivationStore(instanceHome))
	spec := plugin.Spec{Name: entry.Name, Type: entry.Type, URL: entry.URL, WorkspaceRoot: workspace}
	runtime.ConfigureServers([]config.PluginEntry{entry}, []plugin.Spec{spec}, map[string]bool{entry.Name: false})
	runtime.mu.RLock()
	configured := runtime.servers[entry.Name]
	runtime.mu.RUnlock()
	if configured.decision != config.MCPDecisionPending {
		t.Fatalf("ConfigureServers decision = %s, want pending (global activation must be ignored)", configured.decision.Code())
	}
	runtime.UpsertServer(entry, spec, false)
	runtime.mu.RLock()
	upserted := runtime.servers[entry.Name]
	runtime.mu.RUnlock()
	if upserted.decision != config.MCPDecisionPending {
		t.Fatalf("UpsertServer decision = %s, want pending (global activation must be ignored)", upserted.decision.Code())
	}
}
