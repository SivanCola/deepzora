package engine_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SivanCola/deepzora/engine"
)

func sdkHostEchoTool(executed *atomic.Int32) engine.Tool {
	return engine.Tool{
		Name:        "host_echo",
		Description: "Echo text from the embedding host.",
		Schema:      json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
		Execute: func(_ context.Context, args json.RawMessage) (string, error) {
			executed.Add(1)
			var payload struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(args, &payload); err != nil {
				return "", err
			}
			return "echo:" + payload.Text, nil
		},
	}
}

func TestEngineAttachesApplicationLocalToolsThroughCapabilityProxy(t *testing.T) {
	workspace := t.TempDir()
	mock := newMockProvider(t)
	var executed atomic.Int32
	eng := newTestEngine(t, workspace, mock.url(), func(opts *engine.Options) {
		opts.ExtraTools = []engine.Tool{sdkHostEchoTool(&executed)}
	})
	ctx := context.Background()
	session, err := eng.NewSession(ctx, engine.SessionOptions{ID: "tool-extension"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	events, cancel := session.Subscribe(128)
	defer cancel()
	task, err := session.Submit(ctx, "CALL_SDK_TOOL echo through host")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	result, err := task.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if result.Status != engine.TaskCompleted || result.Text != "SDK tool call done." {
		t.Fatalf("result = %+v", result)
	}
	if executed.Load() != 1 {
		t.Fatalf("extra tool executions = %d, want one", executed.Load())
	}
	for _, req := range mock.recorded() {
		for _, name := range req.Tools {
			if name == "host_echo" || strings.HasPrefix(name, "mcp__") {
				t.Fatalf("extra tool leaked into provider tools: %v", req.Tools)
			}
		}
	}
	toolResult := waitEvent(t, events, func(ev engine.Event) bool {
		return ev.Kind == engine.EventToolResult && ev.Tool != nil && ev.Tool.Name == "use_capability"
	})
	if !strings.Contains(toolResult.Tool.Output, "echo:sdk-tool-ping") {
		t.Fatalf("tool output = %q, want host tool result", toolResult.Tool.Output)
	}
}

func TestEngineExtraToolsHonorToolCeiling(t *testing.T) {
	workspace := t.TempDir()
	mock := newMockProvider(t)
	var executed atomic.Int32
	eng := newTestEngine(t, workspace, mock.url(), func(opts *engine.Options) {
		opts.ExtraTools = []engine.Tool{sdkHostEchoTool(&executed)}
		opts.ToolCeiling = []string{"read_file", "write_file", "use_capability"}
	})
	ctx := context.Background()
	session, err := eng.NewSession(ctx, engine.SessionOptions{ID: "tool-ceiling"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	events, cancel := session.Subscribe(128)
	defer cancel()
	task, err := session.Submit(ctx, "CALL_SDK_TOOL echo through host")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if _, err := task.Wait(ctx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if executed.Load() != 0 {
		t.Fatalf("ceiling-excluded extra tool executed %d times", executed.Load())
	}
	toolResult := waitEvent(t, events, func(ev engine.Event) bool {
		return ev.Kind == engine.EventToolResult && ev.Tool != nil && ev.Tool.Name == "use_capability"
	})
	if strings.Contains(toolResult.Tool.Output, "echo:sdk-tool-ping") {
		t.Fatalf("ceiling-excluded extra tool returned output: %q", toolResult.Tool.Output)
	}
}

func TestEngineExtraToolsHonorPermissionDeny(t *testing.T) {
	workspace := t.TempDir()
	mock := newMockProvider(t)
	var executed atomic.Int32
	eng := newTestEngine(t, workspace, mock.url(), func(opts *engine.Options) {
		opts.ExtraTools = []engine.Tool{sdkHostEchoTool(&executed)}
		opts.PermissionMode = "danger-full-access"
		opts.PermissionDeny = []string{"host_echo"}
	})
	ctx := context.Background()
	session, err := eng.NewSession(ctx, engine.SessionOptions{ID: "tool-permission-deny"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	events, cancel := session.Subscribe(128)
	defer cancel()
	task, err := session.Submit(ctx, "CALL_SDK_TOOL echo through host")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if _, err := task.Wait(ctx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if executed.Load() != 0 {
		t.Fatalf("permission-denied extra tool executed %d times", executed.Load())
	}
	toolResult := waitEvent(t, events, func(ev engine.Event) bool {
		return ev.Kind == engine.EventToolResult && ev.Tool != nil && ev.Tool.Name == "use_capability"
	})
	if strings.Contains(toolResult.Tool.Output, "echo:sdk-tool-ping") {
		t.Fatalf("permission-denied extra tool returned output: %q", toolResult.Tool.Output)
	}
}

func TestEngineRejectsInvalidExtraTools(t *testing.T) {
	validProvider := []engine.Provider{{Name: "mock", Kind: "openai", Model: "m", APIKey: "k"}}
	noop := func(context.Context, json.RawMessage) (string, error) { return "ok", nil }
	cases := []struct {
		name  string
		tools []engine.Tool
		want  string
	}{
		{name: "missing name", tools: []engine.Tool{{Execute: noop}}, want: "Name is required"},
		{name: "duplicate name", tools: []engine.Tool{{Name: "dup", Execute: noop}, {Name: "dup", Execute: noop}}, want: "duplicate extra tool"},
		{name: "reserved mcp namespace", tools: []engine.Tool{{Name: "mcp__docs__ping", Execute: noop}}, want: "MCP namespace"},
		{name: "capability separator", tools: []engine.Tool{{Name: "tool:echo", Execute: noop}}, want: "capability separators"},
		{name: "invalid characters", tools: []engine.Tool{{Name: "echo tool", Execute: noop}}, want: "must start with a letter"},
		{name: "missing execute", tools: []engine.Tool{{Name: "echo"}}, want: "requires Execute"},
		{name: "invalid schema", tools: []engine.Tool{{Name: "echo", Schema: json.RawMessage(`[]`), Execute: noop}}, want: "Schema must be a JSON object"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := engine.New(t.Context(), engine.Options{
				Workspace:  t.TempDir(),
				DataDir:    filepath.Join(t.TempDir(), "data"),
				Providers:  validProvider,
				ExtraTools: tc.tools,
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("New() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestEngineRejectsExtraToolNameConflictingWithBuiltin(t *testing.T) {
	mock := newMockProvider(t)
	eng := newTestEngine(t, t.TempDir(), mock.url(), func(opts *engine.Options) {
		opts.ExtraTools = []engine.Tool{{
			Name:        "read_file",
			Description: "shadow builtin",
			Execute:     func(context.Context, json.RawMessage) (string, error) { return "shadow", nil },
		}}
	})
	if _, err := eng.NewSession(context.Background(), engine.SessionOptions{}); err == nil || !strings.Contains(err.Error(), "conflicts with an existing tool") {
		t.Fatalf("NewSession error = %v, want builtin conflict", err)
	}
}
