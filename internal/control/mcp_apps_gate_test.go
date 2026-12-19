package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/permission"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/tool"
)

// newAppsProbeServer is a minimal Streamable-HTTP MCP server that negotiates
// the MCP Apps extension and exposes one app-only tool so AppInstanceTool can
// resolve it from a live catalog.
func newAppsProbeServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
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
				"serverInfo":      map[string]any{"name": "apps-probe", "version": "1"},
				"capabilities": map[string]any{
					"tools": map[string]any{},
					"extensions": map[string]any{
						"io.modelcontextprotocol/ui": map[string]any{"mimeTypes": []any{"text/html;profile=mcp-app"}},
					},
				},
			}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{
				"name":        "app_ping",
				"description": "app probe tool",
				"inputSchema": map[string]any{"type": "object"},
				"_meta": map[string]any{"ui": map[string]any{
					"visibility":  []string{"app"},
					"resourceUri": "ui://apps/ping.html",
				}},
			}}}
		case "tools/call":
			calls.Add(1)
			result = map[string]any{
				"content":           []map[string]any{{"type": "text", "text": "app-pong"}},
				"structuredContent": map[string]any{"ok": true},
			}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func newMCPAppsGatedController(t *testing.T, authorized bool, configure func(*Options)) (*Controller, string, *atomic.Int32) {
	t.Helper()
	t.Setenv("DEEPZORA_CACHE_HOME", t.TempDir())
	srv, calls := newAppsProbeServer(t)
	host := plugin.NewHostWithProfile(plugin.HostProfileDesktopApps)
	t.Cleanup(host.Close)
	reg := tool.NewRegistry()
	opts := Options{Host: host, Registry: reg, PluginCtx: context.Background()}
	if configure != nil {
		configure(&opts)
	}
	ctrl := newOwnedTestController(t, opts)
	spec := plugin.Spec{Name: "apps-probe", Type: "http", URL: srv.URL, Authorized: authorized}
	if _, err := host.Add(t.Context(), spec); err != nil {
		t.Fatalf("host.Add: %v", err)
	}
	// The first published non-empty catalog is generation 1.
	inst := host.RegisterAppInstance("apps-probe", "app_ping", 1, "call-1", "ui://apps/ping.html")
	return ctrl, inst.Token, calls
}

func TestMCPAppCallToolEnforcesControllerGates(t *testing.T) {
	t.Run("authorized installed app tool executes", func(t *testing.T) {
		ctrl, token, calls := newMCPAppsGatedController(t, true, nil)
		raw, err := ctrl.MCPAppCallTool(token, "app_ping", json.RawMessage(`{"value":"x"}`))
		if err != nil {
			t.Fatalf("MCPAppCallTool: %v", err)
		}
		if !strings.Contains(raw, "app-pong") || calls.Load() != 1 {
			t.Fatalf("raw=%q calls=%d, want one successful tools/call", raw, calls.Load())
		}
	})

	t.Run("boot admission predicate allows unregistered app-only tool", func(t *testing.T) {
		ctrl, token, calls := newMCPAppsGatedController(t, true, func(opts *Options) {
			opts.Registry.RestrictAdmission(func(name string) bool { return name == "mcp__apps-probe__app_ping" })
			// Boot exposes the registry admission predicate, not reg.Get: app-only
			// tools are never model-visible registry entries.
			opts.ToolAdmission = opts.Registry.Admitted
		})
		raw, err := ctrl.MCPAppCallTool(token, "app_ping", json.RawMessage(`{}`))
		if err != nil || !strings.Contains(raw, "app-pong") || calls.Load() != 1 {
			t.Fatalf("raw=%q err=%v calls=%d, want app-only tool to execute under admission", raw, err, calls.Load())
		}
	})

	t.Run("tool admission refusal skips dispatch", func(t *testing.T) {
		ctrl, token, calls := newMCPAppsGatedController(t, true, func(opts *Options) {
			opts.Registry.RestrictAdmission(func(name string) bool { return name == "read_file" })
			opts.ToolAdmission = opts.Registry.Admitted
		})
		_, err := ctrl.MCPAppCallTool(token, "app_ping", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "not admitted by this instance") {
			t.Fatalf("err = %v, want tool admission refusal", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("tools/call count = %d, want zero", calls.Load())
		}
	})

	t.Run("server admission refusal skips dispatch", func(t *testing.T) {
		ctrl, token, calls := newMCPAppsGatedController(t, true, func(opts *Options) {
			runtime := agent.NewMCPCapabilityRuntime(context.Background(), opts.Host, nil, opts.Registry, nil)
			runtime.SetServerAdmission(func(server string) bool { return server != "apps-probe" })
			opts.CapabilityRuntime = runtime
		})
		_, err := ctrl.MCPAppCallTool(token, "app_ping", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "MCP server") || !strings.Contains(err.Error(), "not admitted by this instance") {
			t.Fatalf("err = %v, want server admission refusal", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("tools/call count = %d, want zero", calls.Load())
		}
	})

	t.Run("disabled server refusal skips dispatch", func(t *testing.T) {
		ctrl, token, calls := newMCPAppsGatedController(t, true, func(opts *Options) {
			runtime := agent.NewMCPCapabilityRuntime(context.Background(), opts.Host, []plugin.Spec{{Name: "apps-probe"}}, opts.Registry, nil)
			if !runtime.SetServerEnabled("apps-probe", false) {
				t.Fatal("test runtime did not know apps-probe")
			}
			opts.CapabilityRuntime = runtime
		})
		_, err := ctrl.MCPAppCallTool(token, "app_ping", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "not enabled in this session") {
			t.Fatalf("err = %v, want server enabled refusal", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("tools/call count = %d, want zero", calls.Load())
		}
	})

	t.Run("unauthorized server refusal skips dispatch", func(t *testing.T) {
		ctrl, token, calls := newMCPAppsGatedController(t, false, nil)
		_, err := ctrl.MCPAppCallTool(token, "app_ping", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "not authorized") {
			t.Fatalf("err = %v, want authorization refusal", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("tools/call count = %d, want zero", calls.Load())
		}
	})

	t.Run("explicit permission deny skips dispatch", func(t *testing.T) {
		ctrl, token, calls := newMCPAppsGatedController(t, true, func(opts *Options) {
			opts.Policy = permission.New("allow", nil, nil, []string{"mcp__apps-probe__app_ping"})
		})
		_, err := ctrl.MCPAppCallTool(token, "app_ping", json.RawMessage(`{}`))
		if err == nil || !strings.Contains(err.Error(), "denied by permission policy") {
			t.Fatalf("err = %v, want permission deny refusal", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("tools/call count = %d, want zero", calls.Load())
		}
	})
}
