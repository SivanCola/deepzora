package boot

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/provider"
)

func shellToolNameForTest() string {
	if runtime.GOOS == "windows" {
		return "pwsh"
	}
	return "bash"
}

// moduleEffectSetup builds a real runtime with a provider that records the
// provider-visible boundary. The config omits system_prompt so module-aware
// default prompt selection is observable.
func moduleEffectSetup(t *testing.T, kind string) (Options, *effectRecordingProvider) {
	t.Helper()
	isolateConfigHome(t)
	t.Setenv("MODULE_SEARCH_KEY", "test-key")
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	t.Setenv("DEEPZORA_CACHE_HOME", t.TempDir())
	fenceBootTestHistoryCatalog(t)
	root := robustTempDir(t)
	rec := &effectRecordingProvider{}
	provider.Register(kind, func(provider.Config) (provider.Provider, error) { return rec, nil })
	writeFile(t, root, "deepzora.toml", `
default_model = "test-model"
[environment]
enabled = false
[[providers]]
name = "test-model"
kind = "`+kind+`"
models = ["x"]
[[providers]]
name = "search"
kind = "anthropic"
base_url = "http://localhost:9"
api_key_env = "MODULE_SEARCH_KEY"
models = ["search-model"]
web_search = true
`)
	approveWorkspace(t, root)
	opts := withTestSession(t, Options{WorkspaceRoot: root, SessionDir: filepath.Join(root, "sessions"), Sink: event.Discard})
	return opts, rec
}

// writeThenReplyProvider performs one write_file call followed by a final
// answer, proving non-coding sessions can still write summaries.
type writeScriptProvider struct {
	mu      sync.Mutex
	replies int
	reqs    []provider.Request
}

func (p *writeScriptProvider) Name() string { return "module-write-script" }

func (p *writeScriptProvider) Stream(_ context.Context, req provider.Request) (<-chan provider.Chunk, error) {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	reply := p.replies
	p.replies++
	p.mu.Unlock()
	var chunks []provider.Chunk
	if reply == 0 {
		chunks = []provider.Chunk{{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{ID: "write-1", Name: "write_file", Arguments: `{"path":"summary.md","content":"# Summary\n\nDone.\n"}`}}}
	} else {
		chunks = []provider.Chunk{{Type: provider.ChunkText, Text: "summary written"}, {Type: provider.ChunkDone}}
	}
	ch := make(chan provider.Chunk, len(chunks))
	for _, c := range chunks {
		ch <- c
	}
	close(ch)
	return ch, nil
}

func selectionWith(disabled ...modules.ID) *modules.Selection {
	sel := modules.LegacySelection()
	for _, id := range disabled {
		sel = sel.WithEnabled(id, false)
	}
	return &sel
}

func TestEffectCodingModuleDisabledUsesGeneralPromptAndKeepsWriteTool(t *testing.T) {
	isolateConfigHome(t)
	t.Setenv("MODULE_SEARCH_KEY", "test-key")
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	t.Setenv("DEEPZORA_CACHE_HOME", t.TempDir())
	fenceBootTestHistoryCatalog(t)
	root := robustTempDir(t)
	rec := &writeScriptProvider{}
	provider.Register("module-write-script", func(provider.Config) (provider.Provider, error) { return rec, nil })
	writeFile(t, root, "deepzora.toml", `
default_model = "test-model"
[environment]
enabled = false
[[providers]]
name = "test-model"
kind = "module-write-script"
models = ["x"]
[[providers]]
name = "search"
kind = "anthropic"
base_url = "http://localhost:9"
api_key_env = "MODULE_SEARCH_KEY"
models = ["search-model"]
web_search = true
`)
	approveWorkspace(t, root)
	opts := withTestSession(t, Options{WorkspaceRoot: root, SessionDir: filepath.Join(root, "sessions"), Sink: event.Discard, Modules: selectionWith(modules.Coding)})
	result, err := BuildRuntime(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(result.Controller.Close)
	if err := result.Controller.Run(t.Context(), "write a summary"); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(filepath.Join(root, "summary.md")); err != nil || string(body) != "# Summary\n\nDone.\n" {
		t.Fatalf("summary file = %q err=%v", body, err)
	}
	rec.mu.Lock()
	reqs := append([]provider.Request(nil), rec.reqs...)
	rec.mu.Unlock()
	if len(reqs) == 0 {
		t.Fatal("no provider request")
	}
	system := reqs[0].Messages[0].Content
	if !strings.Contains(system, "general-purpose AI agent") || strings.Contains(system, "coding agent") {
		t.Fatalf("system prompt not switched to general default: %s", system[:min(len(system), 200)])
	}
	names := map[string]bool{}
	for _, entry := range result.Controller.AllToolContractEntries() {
		names[entry.Name] = true
	}
	for _, banned := range []string{"code_index", "delete_symbol", "review", "security_review", "init"} {
		if names[banned] {
			t.Fatalf("coding-disabled runtime still registers %q: %v", banned, names)
		}
	}
	for name := range names {
		if strings.HasPrefix(name, "lsp_") {
			t.Fatalf("coding-disabled runtime registered LSP tool %q", name)
		}
	}
	for _, want := range []string{"write_file", "read_file", shellToolNameForTest(), "web_search"} {
		if !names[want] {
			t.Fatalf("general tool %q missing: %v", want, names)
		}
	}
}

func TestEffectRestoredCodingSessionDropsCodingToolsWhenModuleDisabled(t *testing.T) {
	opts, rec := moduleEffectSetup(t, "module-old-session-coding-off")
	first, err := BuildRuntime(t.Context(), opts)
	if err != nil {
		t.Fatalf("initial BuildRuntime: %v", err)
	}
	if err := first.Controller.Run(t.Context(), "original coding session"); err != nil {
		t.Fatalf("initial Run: %v", err)
	}
	ref, _ := first.Controller.SessionRef()
	_, runtime, _ := first.Controller.SessionBinding()
	if err := first.Controller.Snapshot(); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	before := runtime.Session().Snapshot()
	if err := first.Controller.ReleaseSessionRuntimeBinding(); err != nil {
		t.Fatalf("ReleaseSessionRuntimeBinding: %v", err)
	}
	if err := opts.SessionService.Close(t.Context(), ref); err != nil {
		t.Fatalf("close session: %v", err)
	}
	first.Controller.Close()
	restoreOpts := withTestSession(t, Options{
		WorkspaceRoot:     opts.WorkspaceRoot,
		SessionDir:        opts.SessionDir,
		SessionService:    opts.SessionService,
		Sink:              event.Discard,
		AgentPresetSource: &ref,
		Modules:           selectionWith(modules.Coding),
	})
	restored, err := BuildRuntime(t.Context(), restoreOpts)
	if err != nil {
		t.Fatalf("restored BuildRuntime: %v", err)
	}
	defer restored.Controller.Close()
	if _, err := restored.Controller.OpenSession(t.Context(), ref); err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if err := restored.Controller.Run(t.Context(), "restored coding session"); err != nil {
		t.Fatalf("restored Run: %v", err)
	}
	reqs := rec.requests()
	if len(reqs) < 2 {
		t.Fatalf("provider requests = %d, want >= 2", len(reqs))
	}
	latest := reqs[len(reqs)-1]
	system := latest.Messages[0].Content
	if !strings.Contains(system, "general-purpose AI agent") || strings.Contains(system, "coding agent") {
		t.Fatalf("restored coding session did not switch to general prompt: %s", system[:min(len(system), 240)])
	}
	names := map[string]bool{}
	for _, entry := range restored.Controller.AllToolContractEntries() {
		names[entry.Name] = true
	}
	for _, banned := range []string{"code_index", "delete_symbol", "review", "security_review", "init"} {
		if names[banned] {
			t.Fatalf("restored coding-disabled session still registered %q: %v", banned, names)
		}
	}
	for name := range names {
		if strings.HasPrefix(name, "lsp_") {
			t.Fatalf("restored coding-disabled session registered LSP tool %q", name)
		}
	}
	if !names["read_file"] || !names["write_file"] || !names[shellToolNameForTest()] {
		t.Fatalf("restored coding-disabled session lost general tools: %v", names)
	}
	history := restored.Controller.History()
	foundOriginal := false
	for _, message := range history {
		if strings.Contains(message.Content, "original coding session") {
			foundOriginal = true
			break
		}
	}
	if !foundOriginal {
		t.Fatalf("restored session lost older history: %+v", history)
	}
	after, err := opts.SessionService.Query().Snapshot(t.Context(), ref)
	if err != nil {
		t.Fatalf("snapshot restored session: %v", err)
	}
	if len(after.Projection.Messages) == 0 || after.Projection.Messages[0].Content != before.Projection.Messages[0].Content {
		t.Fatalf("restored session changed canonical history")
	}
}
