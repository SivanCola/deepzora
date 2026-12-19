package engine_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SivanCola/deepzora/engine"
)

func newSDKMCPServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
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
				"serverInfo":      map[string]any{"name": "sdk-docs", "version": "1"},
				"capabilities":    map[string]any{"tools": map[string]any{}},
			}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{
				"name":        "ping",
				"description": "extension probe",
				"inputSchema": map[string]any{"type": "object"},
			}}}
		case "tools/call":
			calls.Add(1)
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "sdk-mcp-pong"}}}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestEngineAttachesApplicationMCPServersThroughCapabilityProxy(t *testing.T) {
	workspace := t.TempDir()
	mock := newMockProvider(t)
	srv, hits := newSDKMCPServer(t)
	eng := newTestEngine(t, workspace, mock.url(), func(opts *engine.Options) {
		opts.MCPServers = []engine.MCPServer{{Name: "sdk-docs", URL: srv.URL}}
	})
	ctx := context.Background()
	session, err := eng.NewSession(ctx, engine.SessionOptions{ID: "mcp-extension"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	events, cancel := session.Subscribe(128)
	defer cancel()
	task, err := session.Submit(ctx, "CALL_SDK_MCP ping the extension")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	result, err := task.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if result.Status != engine.TaskCompleted || !strings.Contains(result.Text, "SDK MCP call done.") {
		t.Fatalf("result = %+v", result)
	}
	if hits.Load() == 0 {
		t.Fatal("application MCP server was never contacted")
	}
	for _, req := range mock.recorded() {
		for _, name := range req.Tools {
			if strings.HasPrefix(name, "mcp__") {
				t.Fatalf("direct MCP tool leaked into provider tools: %v", req.Tools)
			}
		}
	}
	toolResult := waitEvent(t, events, func(ev engine.Event) bool {
		return ev.Kind == engine.EventToolResult && ev.Tool != nil && ev.Tool.Name == "use_capability"
	})
	if !strings.Contains(toolResult.Tool.Output, "sdk-mcp-pong") {
		t.Fatalf("tool output = %q, want extension result", toolResult.Tool.Output)
	}
}

func TestEngineRejectsInvalidMCPServerOptions(t *testing.T) {
	validProvider := []engine.Provider{{Name: "mock", Kind: "openai", Model: "m", APIKey: "k"}}
	cases := []struct {
		name   string
		server engine.MCPServer
		want   string
	}{
		{name: "missing name", server: engine.MCPServer{URL: "http://127.0.0.1:1"}, want: "Name is required"},
		{name: "stdio missing command", server: engine.MCPServer{Name: "docs"}, want: "requires Command"},
		{name: "http missing url", server: engine.MCPServer{Name: "docs", Type: "http"}, want: "requires URL"},
		{name: "unsupported transport", server: engine.MCPServer{Name: "docs", Type: "carrier-pigeon"}, want: "unsupported Type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := engine.New(t.Context(), engine.Options{
				Workspace:  t.TempDir(),
				DataDir:    filepath.Join(t.TempDir(), "data"),
				Providers:  validProvider,
				MCPServers: []engine.MCPServer{tc.server},
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("New() error = %v, want %q", err, tc.want)
			}
		})
	}
	t.Run("duplicate names", func(t *testing.T) {
		_, err := engine.New(t.Context(), engine.Options{
			Workspace: t.TempDir(),
			DataDir:   filepath.Join(t.TempDir(), "data"),
			Providers: validProvider,
			MCPServers: []engine.MCPServer{
				{Name: "docs", URL: "http://127.0.0.1:1"},
				{Name: "docs", URL: "http://127.0.0.1:2"},
			},
		})
		if err == nil || !strings.Contains(err.Error(), "duplicate MCP server") {
			t.Fatalf("New() error = %v, want duplicate server error", err)
		}
	})
}
