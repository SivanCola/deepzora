package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/tool"
)

func newSharedHostPromptResourceProbe(t *testing.T) (*httptest.Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	var promptGets, resourceReads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2026-07-28",
				"serverInfo":      map[string]any{"name": "shared-probe", "version": "1"},
				"capabilities": map[string]any{
					"tools": map[string]any{}, "prompts": map[string]any{}, "resources": map[string]any{},
				},
			}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{
				"name": "ping", "description": "probe", "inputSchema": map[string]any{"type": "object"},
			}}}
		case "prompts/list":
			result = map[string]any{"prompts": []map[string]any{{
				"name": "summarize", "description": "probe prompt", "arguments": []map[string]any{},
			}}}
		case "prompts/get":
			promptGets.Add(1)
			result = map[string]any{"messages": []map[string]any{{
				"role": "user", "content": map[string]any{"type": "text", "text": "PROMPT-BODY"},
			}}}
		case "resources/list":
			result = map[string]any{"resources": []map[string]any{{
				"uri": "doc://probe", "name": "probe", "mimeType": "text/plain",
			}}}
		case "resources/read":
			resourceReads.Add(1)
			result = map[string]any{"contents": []map[string]any{{
				"uri": "doc://probe", "mimeType": "text/plain", "text": "RESOURCE-SECRET",
			}}}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv, &promptGets, &resourceReads
}

func newSharedHostAccessController(t *testing.T, host *plugin.Host, workspace string, admit func(string) bool) *Controller {
	t.Helper()
	reg := tool.NewRegistry()
	runtime := agent.NewMCPCapabilityRuntime(context.Background(), host, nil, reg, nil)
	runtime.SetServerAdmission(admit)
	return newOwnedTestController(t, Options{
		Host: host, Registry: reg, PluginCtx: context.Background(),
		WorkspaceRoot: workspace, CapabilityRuntime: runtime,
	})
}

func TestSharedHostMCPPromptsAndResourcesFollowControllerAdmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv, promptGets, resourceReads := newSharedHostPromptResourceProbe(t)
	workspace := t.TempDir()
	host := plugin.NewHost()
	t.Cleanup(host.Close)
	allowed := newSharedHostAccessController(t, host, workspace, func(name string) bool { return name == "shared" })
	if _, err := allowed.ConnectMCPServer(config.PluginEntry{Name: "shared", Type: "http", URL: srv.URL}); err != nil {
		t.Fatalf("ConnectMCPServer: %v", err)
	}
	host.StartPhaseB(ctx, event.Discard)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(host.Prompts()) > 0 && len(host.Resources()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(host.Prompts()) == 0 || len(host.Resources()) == 0 {
		t.Fatalf("shared probe did not publish prompts/resources: prompts=%+v resources=%+v", host.Prompts(), host.Resources())
	}

	text, found, err := allowed.MCPPrompt(ctx, "/mcp__shared__summarize hi")
	if err != nil || !found || !strings.Contains(text, "PROMPT-BODY") {
		t.Fatalf("admitted MCPPrompt = (%q, %v, %v), want PROMPT-BODY", text, found, err)
	}
	block, errs := allowed.ResolveRefs(ctx, "see @shared:doc://probe")
	if len(errs) != 0 || !strings.Contains(block, "RESOURCE-SECRET") {
		t.Fatalf("admitted ResolveRefs = (%q, %v), want RESOURCE-SECRET", block, errs)
	}
	beforePrompts, beforeResources := promptGets.Load(), resourceReads.Load()

	excluded := newSharedHostAccessController(t, host, workspace, func(string) bool { return false })
	if text, found, err := excluded.MCPPrompt(ctx, "/mcp__shared__summarize hi"); err != nil || found || strings.Contains(text, "PROMPT-BODY") {
		t.Fatalf("excluded MCPPrompt = (%q, %v, %v), want unavailable", text, found, err)
	}
	block, _ = excluded.ResolveRefs(ctx, "see @shared:doc://probe")
	if strings.Contains(block, "RESOURCE-SECRET") {
		t.Fatalf("excluded ResolveRefs leaked resource: %q", block)
	}
	if _, err := excluded.mcp.readResource(ctx, "shared", "doc://probe"); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("excluded readResource err = %v, want not available", err)
	}
	if names := excluded.mcp.serverNames(); len(names) != 0 {
		t.Fatalf("excluded serverNames = %v, want none", names)
	}

	notEnabled := newSharedHostAccessController(t, host, workspace, func(string) bool { return true })
	if text, found, err := notEnabled.MCPPrompt(ctx, "/mcp__shared__summarize hi"); err != nil || found || strings.Contains(text, "PROMPT-BODY") {
		t.Fatalf("not-enabled MCPPrompt = (%q, %v, %v), want unavailable", text, found, err)
	}
	block, _ = notEnabled.ResolveRefs(ctx, "see @shared:doc://probe")
	if strings.Contains(block, "RESOURCE-SECRET") {
		t.Fatalf("not-enabled ResolveRefs leaked resource: %q", block)
	}
	if _, err := notEnabled.mcp.readResource(ctx, "shared", "doc://probe"); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("not-enabled readResource err = %v, want not available", err)
	}
	if promptGets.Load() != beforePrompts || resourceReads.Load() != beforeResources {
		t.Fatalf("denied controllers reached shared server: prompts %d->%d resources %d->%d",
			beforePrompts, promptGets.Load(), beforeResources, resourceReads.Load())
	}
	allowedConnected, _ := allowed.mcpConnectionState()
	if !allowedConnected["shared"] {
		t.Fatalf("allowed capability state = %v, want shared connected", allowedConnected)
	}
	excludedConnected, excludedFailed := excluded.mcpConnectionState()
	if len(excludedConnected) != 0 || len(excludedFailed) != 0 {
		t.Fatalf("excluded capability state = connected %v failed %v, want empty", excludedConnected, excludedFailed)
	}
	notEnabledConnected, _ := notEnabled.mcpConnectionState()
	if len(notEnabledConnected) != 0 {
		t.Fatalf("not-enabled capability state = %v, want empty", notEnabledConnected)
	}
	negotiated := func(views []plugin.CapabilityView) bool {
		for _, view := range views {
			if view.ID == plugin.CapabilityIDProtocol {
				return view.Negotiated
			}
		}
		return false
	}
	if !negotiated(allowed.MCPCapabilityViews()) {
		t.Fatalf("allowed capability views = %+v, want negotiated", allowed.MCPCapabilityViews())
	}
	if negotiated(excluded.MCPCapabilityViews()) {
		t.Fatalf("excluded capability views leaked sibling connection: %+v", excluded.MCPCapabilityViews())
	}
	if negotiated(notEnabled.MCPCapabilityViews()) {
		t.Fatalf("not-enabled capability views leaked sibling connection: %+v", notEnabled.MCPCapabilityViews())
	}
	if servers := allowed.MCPServers(); len(servers) != 1 || servers[0].Name != "shared" {
		t.Fatalf("allowed MCPServers = %+v, want shared", servers)
	}
	if servers := excluded.MCPServers(); len(servers) != 0 {
		t.Fatalf("excluded MCPServers leaked sibling server: %+v", servers)
	}
	if servers := notEnabled.MCPServers(); len(servers) != 0 {
		t.Fatalf("not-enabled MCPServers leaked sibling server: %+v", servers)
	}
	for name, ctrl := range map[string]*Controller{"allowed": allowed, "excluded": excluded, "not-enabled": notEnabled} {
		if failures := ctrl.MCPFailures(); len(failures) != 0 {
			t.Fatalf("%s MCPFailures = %+v, want none", name, failures)
		}
		if connecting := ctrl.MCPConnectingServers(); len(connecting) != 0 {
			t.Fatalf("%s MCPConnectingServers = %+v, want none", name, connecting)
		}
	}
	if prompts := allowed.MCPPrompts(); len(prompts) != 1 || prompts[0].Server != "shared" {
		t.Fatalf("allowed MCPPrompts = %+v, want shared prompt", prompts)
	}
	if names := allowed.MCPServerNames(); len(names) != 1 || names[0] != "shared" {
		t.Fatalf("allowed MCPServerNames = %v, want shared", names)
	}
	if prompts := excluded.MCPPrompts(); len(prompts) != 0 {
		t.Fatalf("excluded MCPPrompts leaked sibling prompt: %+v", prompts)
	}
	if names := excluded.MCPServerNames(); len(names) != 0 {
		t.Fatalf("excluded MCPServerNames leaked sibling server: %v", names)
	}
	if prompts := notEnabled.MCPPrompts(); len(prompts) != 0 {
		t.Fatalf("not-enabled MCPPrompts leaked sibling prompt: %+v", prompts)
	}
	if names := notEnabled.MCPServerNames(); len(names) != 0 {
		t.Fatalf("not-enabled MCPServerNames leaked sibling server: %v", names)
	}
}
