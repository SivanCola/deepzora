package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/tool"
)

func newLifecycleMCPProbe(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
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
				"serverInfo":      map[string]any{"name": "lifecycle", "version": "1"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{
				"name":        "ping",
				"description": "lifecycle probe",
				"inputSchema": map[string]any{"type": "object"},
			}}}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func newLifecycleMCPController(t *testing.T, workspace string, admit func(string) bool) *Controller {
	t.Helper()
	host := plugin.NewHost()
	t.Cleanup(host.Close)
	reg := tool.NewRegistry()
	opts := Options{Host: host, Registry: reg, PluginCtx: context.Background(), WorkspaceRoot: workspace}
	if admit != nil {
		runtime := agent.NewMCPCapabilityRuntime(context.Background(), host, nil, reg, nil)
		runtime.SetServerAdmission(admit)
		opts.CapabilityRuntime = runtime
	}
	return newOwnedTestController(t, opts)
}

// TestMCPLifecycleAdmissionRefusesExcludedServerBeforeSideEffects verifies the
// direct host MCP lifecycle entry points consult the instance server admission
// (preset ∩ ToolCeiling) before connecting a process/client or persisting a
// user-global install.
func TestMCPLifecycleAdmissionRefusesExcludedServerBeforeSideEffects(t *testing.T) {
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	workspace := t.TempDir()
	t.Chdir(workspace)
	srv, hits := newLifecycleMCPProbe(t)
	denyBlocked := func(server string) bool { return server != "blocked" }
	entry := config.PluginEntry{Name: "blocked", Type: "http", URL: srv.URL}

	operations := []struct {
		name string
		call func(*Controller) (int, error)
	}{
		{name: "ConnectMCPServer", call: func(c *Controller) (int, error) { return c.ConnectMCPServer(entry) }},
		{name: "RegisterMCPServerOnDemand", call: func(c *Controller) (int, error) { return c.RegisterMCPServerOnDemand(entry) }},
		{name: "AddMCPServer", call: func(c *Controller) (int, error) { return c.AddMCPServer(entry) }},
	}
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			ctrl := newLifecycleMCPController(t, workspace, denyBlocked)
			if _, err := op.call(ctrl); err == nil || !strings.Contains(err.Error(), "excluded by agent preset") || !strings.Contains(err.Error(), "tool ceiling") {
				t.Fatalf("error = %v, want admission refusal mentioning preset and tool ceiling", err)
			}
			if hits.Load() != 0 {
				t.Fatalf("excluded MCP server received %d HTTP requests", hits.Load())
			}
		})
	}
	if _, err := os.Stat(config.UserConfigPath()); !os.IsNotExist(err) {
		t.Fatalf("AddMCPServer persisted config for an excluded server: %v", err)
	}
	importCtrl := newLifecycleMCPController(t, workspace, denyBlocked)
	if _, _, _, _, _, _, err := importCtrl.ImportMCPEntries([]config.PluginEntry{entry}); err == nil || !strings.Contains(err.Error(), "excluded by agent preset") {
		t.Fatalf("ImportMCPEntries error = %v, want admission refusal", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("excluded MCP import received %d HTTP requests", hits.Load())
	}
	if _, err := os.Stat(config.UserConfigPath()); !os.IsNotExist(err) {
		t.Fatalf("ImportMCPEntries persisted config for an excluded server: %v", err)
	}

	allowed := newLifecycleMCPController(t, workspace, func(string) bool { return true })
	if n, err := allowed.ConnectMCPServer(config.PluginEntry{Name: "allowed", Type: "http", URL: srv.URL}); err != nil || n < 1 {
		t.Fatalf("allowed ConnectMCPServer = (%d, %v), want at least one tool", n, err)
	}
	if hits.Load() == 0 {
		t.Fatal("allowed MCP server was never contacted; stub is not reachable")
	}
}
