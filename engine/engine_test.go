package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/engine"
)

type recordedRequest struct {
	Auth  string
	Model string
	Tools []string
	Body  map[string]any
}

type mockProvider struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []recordedRequest
}

func newMockProvider(t *testing.T) *mockProvider {
	t.Helper()
	m := &mockProvider{}
	m.server = httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockProvider) url() string { return m.server.URL }

func (m *mockProvider) recorded() []recordedRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]recordedRequest(nil), m.requests...)
}

func (m *mockProvider) serve(w http.ResponseWriter, r *http.Request) {
	bodyBytes, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(bodyBytes, &body)
	messages, _ := body["messages"].([]any)
	var tools []string
	if rawTools, ok := body["tools"].([]any); ok {
		for _, item := range rawTools {
			if obj, ok := item.(map[string]any); ok {
				if fn, ok := obj["function"].(map[string]any); ok {
					if name, ok := fn["name"].(string); ok {
						tools = append(tools, name)
					}
				}
			}
		}
	}
	model, _ := body["model"].(string)
	m.mu.Lock()
	m.requests = append(m.requests, recordedRequest{Auth: r.Header.Get("Authorization"), Model: model, Tools: tools, Body: body})
	m.mu.Unlock()

	lastUser := ""
	lastUserIndex := -1
	for i, item := range messages {
		msg, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if role, _ := msg["role"].(string); role == "user" {
			lastUser, _ = msg["content"].(string)
			lastUserIndex = i
		}
	}
	hasToolResult := false
	for i := lastUserIndex + 1; i >= 0 && i < len(messages); i++ {
		if msg, ok := messages[i].(map[string]any); ok {
			if role, _ := msg["role"].(string); role == "tool" {
				hasToolResult = true
			}
		}
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		// non-streaming fallback
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	send := func(payload string) {
		_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
		if flusher != nil {
			flusher.Flush()
		}
	}
	textResponse := func(text string) {
		chunk, _ := json.Marshal(map[string]any{
			"id": "chatcmpl-mock", "object": "chat.completion.chunk", "model": model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": text}, "finish_reason": "stop"}},
		})
		send(string(chunk))
		usage, _ := json.Marshal(map[string]any{
			"id": "chatcmpl-mock", "object": "chat.completion.chunk", "model": model,
			"choices": []any{},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 4, "total_tokens": 14},
		})
		send(string(usage))
		send("[DONE]")
	}
	toolCall := func(name, args string) {
		chunk, _ := json.Marshal(map[string]any{
			"id": "chatcmpl-mock", "object": "chat.completion.chunk", "model": model,
			"choices": []map[string]any{{
				"index": 0,
				"delta": map[string]any{"role": "assistant", "tool_calls": []map[string]any{{
					"index": 0, "id": "call_1", "type": "function",
					"function": map[string]any{"name": name, "arguments": args},
				}}},
				"finish_reason": "tool_calls",
			}},
		})
		send(string(chunk))
		usage, _ := json.Marshal(map[string]any{
			"id": "chatcmpl-mock", "object": "chat.completion.chunk", "model": model,
			"choices": []any{},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 4, "total_tokens": 14},
		})
		send(string(usage))
		send("[DONE]")
	}
	switch {
	case strings.Contains(lastUser, "SLOW"):
		chunk, _ := json.Marshal(map[string]any{
			"id": "chatcmpl-mock", "object": "chat.completion.chunk", "model": model,
			"choices": []map[string]any{{"index": 0, "delta": map[string]any{"role": "assistant", "content": "working"}, "finish_reason": ""}},
		})
		send(string(chunk))
		<-r.Context().Done()
	case strings.Contains(lastUser, "WRITE_SUMMARY") && !hasToolResult:
		args, _ := json.Marshal(map[string]any{"path": "summary.md", "content": "# Summary\n\nOrganized docs.\n"})
		toolCall("write_file", string(args))
	case strings.Contains(lastUser, "WRITE_SUMMARY"):
		textResponse("Summary written.")
	case strings.Contains(lastUser, "DENY_WRITE") && !hasToolResult:
		args, _ := json.Marshal(map[string]any{"path": "denied.md", "content": "SHOULD NOT BE WRITTEN\n"})
		toolCall("write_file", string(args))
	case strings.Contains(lastUser, "DENY_WRITE"):
		textResponse("Write declined.")
	case strings.Contains(lastUser, "READ_DOCS") && !hasToolResult:
		args, _ := json.Marshal(map[string]any{"path": "docs/guide.md"})
		toolCall("read_file", string(args))
	case strings.Contains(lastUser, "READ_DOCS"):
		textResponse("Read the guide.")
	case strings.Contains(lastUser, "CALL_SDK_MCP") && !hasToolResult:
		args, _ := json.Marshal(map[string]any{
			"action": "call", "capability_id": "mcp-tool:sdk-docs/ping", "arguments": map[string]any{},
		})
		toolCall("use_capability", string(args))
	case strings.Contains(lastUser, "CALL_SDK_MCP"):
		textResponse("SDK MCP call done.")
	case strings.Contains(lastUser, "CALL_SDK_TOOL") && !hasToolResult:
		args, _ := json.Marshal(map[string]any{
			"action": "call", "capability_id": "tool:host_echo", "arguments": map[string]any{"text": "sdk-tool-ping"},
		})
		toolCall("use_capability", string(args))
	case strings.Contains(lastUser, "CALL_SDK_TOOL"):
		textResponse("SDK tool call done.")
	default:
		textResponse("Hello from mock: " + lastUser)
	}
}

func newTestEngine(t *testing.T, workspace string, providerURL string, mutate func(*engine.Options)) *engine.Engine {
	t.Helper()
	opts := engine.Options{
		Workspace: workspace,
		DataDir:   filepath.Join(t.TempDir(), "engine-data"),
		Providers: []engine.Provider{{
			Name: "mock", Kind: "openai", BaseURL: providerURL, Model: "mock-model", APIKey: "sdk-test-key",
		}},
		SystemPrompt:   "You are a documentation assistant.",
		PermissionMode: "workspace-write",
		PermissionAsk:  []string{"write_file"},
		BuiltinTools:   []string{"read_file", "write_file"},
	}
	if mutate != nil {
		mutate(&opts)
	}
	eng, err := engine.New(context.Background(), opts)
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	return eng
}

func waitEvent(t *testing.T, ch <-chan engine.Event, match func(engine.Event) bool) engine.Event {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("event channel closed")
			}
			if match(ev) {
				return ev
			}
		case <-deadline:
			t.Fatal("timed out waiting for event")
		}
	}
}

func TestEngineDocsAssistantApprovalAndEvents(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "docs", "guide.md"), []byte("# Guide\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mock := newMockProvider(t)
	eng := newTestEngine(t, workspace, mock.url(), nil)
	ctx := context.Background()
	session, err := eng.NewSession(ctx, engine.SessionOptions{ID: "docs-session"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if session.ID() != "docs-session" {
		t.Fatalf("session id = %q", session.ID())
	}
	events, cancel := session.Subscribe(128)
	defer cancel()
	task, err := session.Submit(ctx, "READ_DOCS summarize the guide")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	result, err := task.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if result.Status != engine.TaskCompleted || result.Text != "Read the guide." {
		t.Fatalf("result = %+v", result)
	}
	toolResult := waitEvent(t, events, func(ev engine.Event) bool {
		return ev.Kind == engine.EventToolResult && ev.Tool != nil && ev.Tool.Name == "read_file"
	})
	if toolResult.InstanceID != eng.ID() || toolResult.SessionID != "docs-session" || toolResult.TaskID != task.ID() {
		t.Fatalf("event identity = %+v", toolResult)
	}
	if !strings.Contains(toolResult.Tool.Output, "Guide") {
		t.Fatalf("tool output = %q", toolResult.Tool.Output)
	}

	// A write requires an explicit fresh approval because write_file is on the
	// ask list. Approve once and verify the file appears exactly once.
	task, err = session.Submit(ctx, "WRITE_SUMMARY create summary")
	if err != nil {
		t.Fatalf("Submit write: %v", err)
	}
	approvalEvent := waitEvent(t, events, func(ev engine.Event) bool {
		return ev.Kind == engine.EventApprovalRequest && ev.TaskID == task.ID()
	})
	if approvalEvent.Approval == nil || approvalEvent.Approval.Tool != "write_file" {
		t.Fatalf("approval event = %+v", approvalEvent)
	}
	if _, err := os.Stat(filepath.Join(workspace, "summary.md")); !os.IsNotExist(err) {
		t.Fatal("file was written before approval")
	}
	if err := session.Approve(ctx, approvalEvent.Approval.ID, engine.ApprovalDecision{Allow: true}); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	result, err = task.Wait(ctx)
	if err != nil {
		t.Fatalf("write Wait: %v", err)
	}
	if result.Status != engine.TaskCompleted {
		t.Fatalf("write result = %+v", result)
	}
	data, err := os.ReadFile(filepath.Join(workspace, "summary.md"))
	if err != nil || string(data) != "# Summary\n\nOrganized docs.\n" {
		t.Fatalf("summary = %q, %v", data, err)
	}
	if strings.Count(string(data), "Organized docs") != 1 {
		t.Fatal("write ran more than once")
	}

	// Deny keeps the file untouched.
	task, err = session.Submit(ctx, "DENY_WRITE refuse this write")
	if err != nil {
		t.Fatalf("Submit deny: %v", err)
	}
	approvalEvent = waitEvent(t, events, func(ev engine.Event) bool {
		return ev.Kind == engine.EventApprovalRequest && ev.TaskID == task.ID()
	})
	if err := session.Approve(ctx, approvalEvent.Approval.ID, engine.ApprovalDecision{Allow: false}); err != nil {
		t.Fatalf("deny Approve: %v", err)
	}
	result, err = task.Wait(ctx)
	if err != nil {
		t.Fatalf("deny Wait: %v", err)
	}
	if result.Status != engine.TaskCompleted {
		t.Fatalf("deny result = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(workspace, "denied.md")); !os.IsNotExist(err) {
		t.Fatal("denied write changed the file")
	}

	requests := mock.recorded()
	if len(requests) < 4 {
		t.Fatalf("requests = %d", len(requests))
	}
	for _, req := range requests {
		if req.Auth != "Bearer sdk-test-key" {
			t.Fatalf("auth header = %q", req.Auth)
		}
		if req.Model != "mock-model" {
			t.Fatalf("model = %q", req.Model)
		}
		for _, tool := range req.Tools {
			if tool != "read_file" && tool != "write_file" && tool != "ask" && tool != "use_capability" {
				t.Fatalf("unexpected builtin tool exposed: %s", tool)
			}
		}
	}
}

func TestEngineTaskCancelSettlesOnceAndStatusIsQueryable(t *testing.T) {
	workspace := t.TempDir()
	mock := newMockProvider(t)
	eng := newTestEngine(t, workspace, mock.url(), nil)
	session, err := eng.NewSession(context.Background(), engine.SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := session.Subscribe(128)
	defer cancel()
	task, err := session.Submit(context.Background(), "SLOW wait forever")
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, events, func(ev engine.Event) bool {
		return ev.Kind == engine.EventText && ev.TaskID == task.ID()
	})
	if err := task.Cancel(); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	// Repeated cancel is idempotent.
	if err := task.Cancel(); err != nil {
		t.Fatalf("second Cancel: %v", err)
	}
	result, err := task.Wait(context.Background())
	if !errors.Is(err, engine.ErrTaskCancelled) || result.Status != engine.TaskCancelled || !result.Cancelled {
		t.Fatalf("cancelled result = %+v, err = %v", result, err)
	}
	// Settled outcome is stable through every query path.
	again, err := task.Wait(context.Background())
	if !errors.Is(err, engine.ErrTaskCancelled) || !reflect.DeepEqual(again, result) {
		t.Fatalf("second Wait = %+v, %v", again, err)
	}
	stored, ok := session.Task(task.ID())
	if !ok || stored != task {
		t.Fatal("task not queryable by id")
	}
	if got, ok := stored.Result(); !ok || !reflect.DeepEqual(got, result) {
		t.Fatalf("stored result = %+v, %v", got, ok)
	}
	if task.Status() != engine.TaskCancelled {
		t.Fatalf("status = %s", task.Status())
	}
	if err := task.Cancel(); err != nil {
		t.Fatalf("cancel after settle: %v", err)
	}
	// The session remains usable after cancellation.
	next, err := session.Submit(context.Background(), "hello again")
	if err != nil {
		t.Fatalf("submit after cancel: %v", err)
	}
	nextResult, err := next.Wait(context.Background())
	if err != nil || nextResult.Status != engine.TaskCompleted {
		t.Fatalf("next task = %+v, %v", nextResult, err)
	}
	// TurnDone for the cancelled task was emitted exactly once.
	count := 0
	for {
		select {
		case ev := <-events:
			if ev.Kind == engine.EventTurnDone && ev.TaskID == task.ID() {
				count++
			}
		default:
			if count != 1 {
				t.Fatalf("cancelled TurnDone count = %d, want 1", count)
			}
			return
		}
	}
}

func TestEnginePersistenceResumeAndClose(t *testing.T) {
	workspace := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "shared-data")
	mock := newMockProvider(t)
	eng := newTestEngine(t, workspace, mock.url(), func(o *engine.Options) { o.DataDir = dataDir })
	session, err := eng.NewSession(context.Background(), engine.SessionOptions{ID: "persisted"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := session.Run(context.Background(), "hello persist")
	if err != nil || result.Status != engine.TaskCompleted {
		t.Fatalf("Run = %+v, %v", result, err)
	}
	if err := eng.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := eng.Close(context.Background()); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, err := eng.NewSession(context.Background(), engine.SessionOptions{}); !errors.Is(err, engine.ErrClosed) {
		t.Fatalf("NewSession after close = %v", err)
	}

	eng2 := newTestEngine(t, workspace, mock.url(), func(o *engine.Options) { o.DataDir = dataDir })
	infos, err := eng2.Sessions(context.Background())
	if err != nil || len(infos) != 1 || infos[0].ID != "persisted" {
		t.Fatalf("Sessions = %+v, %v", infos, err)
	}
	resumed, err := eng2.OpenSession(context.Background(), "persisted")
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if _, err := eng2.OpenSession(context.Background(), "persisted"); !errors.Is(err, engine.ErrSessionOpen) {
		t.Fatalf("duplicate OpenSession = %v", err)
	}
	if len(resumed.Messages()) == 0 {
		t.Fatal("resumed session lost history")
	}
	next, err := resumed.Run(context.Background(), "hello resumed")
	if err != nil || next.Status != engine.TaskCompleted {
		t.Fatalf("resumed Run = %+v, %v", next, err)
	}
	if err := resumed.Close(context.Background()); err != nil {
		t.Fatalf("session Close: %v", err)
	}
	if _, err := resumed.Submit(context.Background(), "x"); !errors.Is(err, engine.ErrSessionClosed) {
		t.Fatalf("Submit after session Close = %v", err)
	}
}

func TestEngineTwoInstancesStayIsolated(t *testing.T) {
	envBefore := append([]string(nil), os.Environ()...)
	workspaceA := t.TempDir()
	workspaceB := t.TempDir()
	mockA := newMockProvider(t)
	mockB := newMockProvider(t)
	engA := newTestEngine(t, workspaceA, mockA.url(), func(o *engine.Options) {
		o.Providers[0].APIKey = "key-A"
		o.DataDir = filepath.Join(t.TempDir(), "data-a")
	})
	engB := newTestEngine(t, workspaceB, mockB.url(), func(o *engine.Options) {
		o.Providers[0].APIKey = "key-B"
		o.DataDir = filepath.Join(t.TempDir(), "data-b")
	})
	sessionA, err := engA.NewSession(context.Background(), engine.SessionOptions{ID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	sessionB, err := engB.NewSession(context.Background(), engine.SessionOptions{ID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, pair := range []struct {
		s  *engine.Session
		in string
	}{{sessionA, "hello A"}, {sessionB, "hello B"}} {
		wg.Add(1)
		go func(s *engine.Session, in string) {
			defer wg.Done()
			if res, err := s.Run(context.Background(), in); err != nil || res.Status != engine.TaskCompleted {
				errs <- fmt.Errorf("%s: %+v, %v", in, res, err)
			}
		}(pair.s, pair.in)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if got := mockA.recorded(); len(got) == 0 || got[0].Auth != "Bearer key-A" {
		t.Fatalf("provider A auth = %+v", got)
	}
	if got := mockB.recorded(); len(got) == 0 || got[0].Auth != "Bearer key-B" {
		t.Fatalf("provider B auth = %+v", got)
	}
	if infos, err := engA.Sessions(context.Background()); err != nil || len(infos) != 1 || infos[0].ID != "a" {
		t.Fatalf("engine A sessions = %+v, %v", infos, err)
	}
	if infos, err := engB.Sessions(context.Background()); err != nil || len(infos) != 1 || infos[0].ID != "b" {
		t.Fatalf("engine B sessions = %+v, %v", infos, err)
	}
	if err := engA.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Closing A must not disturb B.
	if res, err := sessionB.Run(context.Background(), "still alive"); err != nil || res.Status != engine.TaskCompleted {
		t.Fatalf("engine B after A close = %+v, %v", res, err)
	}
	if err := engB.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(envBefore, os.Environ()) {
		t.Fatal("SDK modified the host process environment")
	}
}

func TestEngineBuiltinSelectionAndToolCeiling(t *testing.T) {
	mock := newMockProvider(t)
	workspace := t.TempDir()
	eng := newTestEngine(t, workspace, mock.url(), func(o *engine.Options) {
		o.PermissionAsk = nil
		o.BuiltinTools = []string{}
		o.ToolCeiling = []string{}
	})
	session, err := eng.NewSession(context.Background(), engine.SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Run(context.Background(), "hello without tools"); err != nil {
		t.Fatal(err)
	}
	requests := mock.recorded()
	if len(requests) != 1 {
		t.Fatalf("requests = %d", len(requests))
	}
	if len(requests[0].Tools) != 0 {
		t.Fatalf("explicit empty selection still exposed tools: %v", requests[0].Tools)
	}
}

func TestEngineRejectsUnknownDisabledModule(t *testing.T) {
	dataDir := t.TempDir()
	_, err := engine.New(t.Context(), engine.Options{
		Workspace:       t.TempDir(),
		DataDir:         dataDir,
		DisabledModules: []string{"codng"},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown disabled module") {
		t.Fatalf("New with unknown disabled module = %v, want rejection", err)
	}
}

func TestEngineDisabledCodingModuleRemovesCodeToolsAndUsesGeneralPrompt(t *testing.T) {
	mock := newMockProvider(t)
	workspace := t.TempDir()
	eng := newTestEngine(t, workspace, mock.url(), func(o *engine.Options) {
		o.SystemPrompt = ""
		o.PermissionMode = "danger-full-access"
		o.BuiltinTools = []string{"read_file", "code_index", "delete_symbol"}
		o.DisabledModules = []string{"coding"}
	})
	session, err := eng.NewSession(context.Background(), engine.SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	requests := mock.recorded()
	if len(requests) != 1 {
		t.Fatalf("requests = %d", len(requests))
	}
	for _, name := range requests[0].Tools {
		if name == "code_index" || name == "delete_symbol" {
			t.Fatalf("coding-disabled engine exposed %q: %v", name, requests[0].Tools)
		}
	}
	if !strings.Contains(requests[0].Body["messages"].([]any)[0].(map[string]any)["content"].(string), "general-purpose AI agent") {
		t.Fatal("coding-disabled engine did not use the general default system prompt")
	}
}
