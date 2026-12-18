package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/tool"
)

func TestCapabilityProxyRefusesUnadmittedMCPTool(t *testing.T) {
	reg := tool.NewRegistry()
	reg.SetAdmission(func(name string) bool { return name != "mcp__docs__search" })
	proxy := &UseCapabilityTool{registry: reg}
	resolved, err := proxy.ResolveCall(context.Background(), json.RawMessage(`{"action":"call","capability_id":"mcp-tool:docs/search","arguments":{}}`))
	if err != nil {
		t.Fatalf("ResolveCall: %v", err)
	}
	if !resolved.Unavailable || !resolved.SkipExecute || !strings.Contains(resolved.Result, "not admitted") {
		t.Fatalf("resolved = %+v, want unavailable refusal for unadmitted MCP tool", resolved)
	}
}
