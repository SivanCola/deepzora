package service

import (
	"strings"
	"testing"
)

func TestMCPRegistryClientUsesBaseURLOverride(t *testing.T) {
	isolateDesktopUserDirs(t)
	t.Setenv("DEEPZORA_MCP_REGISTRY_URL", "http://127.0.0.1:18081")
	app := NewApp()
	if got := app.mcpRegistryClient().BaseURL; got != "http://127.0.0.1:18081" {
		t.Fatalf("registry BaseURL = %q, want override", got)
	}
	t.Setenv("DEEPZORA_MCP_REGISTRY_URL", "")
	if got := app.mcpRegistryClient().BaseURL; !strings.HasPrefix(got, "https://registry.modelcontextprotocol.io") {
		t.Fatalf("registry BaseURL = %q, want default", got)
	}
}
