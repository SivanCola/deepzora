package boot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SivanCola/deepzora/internal/browserhost"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
	"github.com/SivanCola/deepzora/internal/tool"
)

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
	for _, want := range []string{"write_file", "read_file", "bash", "web_search"} {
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
	if !names["read_file"] || !names["write_file"] || !names["bash"] {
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

func TestEffectBrowserModuleDisabledNeverCallsProviderAndKeepsWebSearch(t *testing.T) {
	opts, rec := moduleEffectSetup(t, "module-browser-off")
	calls := 0
	opts.BrowserTools = func(config.BrowserConfig, []string) ([]tool.Tool, func()) {
		calls++
		return nil, nil
	}
	opts.Modules = selectionWith(modules.Browser)
	result, err := BuildRuntime(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(result.Controller.Close)
	if calls != 0 {
		t.Fatalf("browser provider called %d times while module disabled", calls)
	}
	names := map[string]bool{}
	for _, entry := range result.Controller.AllToolContractEntries() {
		names[entry.Name] = true
	}
	for name := range names {
		if strings.HasPrefix(name, "browser") {
			t.Fatalf("browser tool %q registered while module disabled", name)
		}
	}
	if !names["web_search"] || !names["read_file"] || !names["write_file"] {
		t.Fatalf("web/file tools missing when browser disabled: %v", names)
	}
	if err := result.Controller.Run(t.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	if len(rec.requests()) == 0 {
		t.Fatal("session did not run with browser disabled")
	}
}

func TestEffectBrowserModuleEnabledInjectsProviderTools(t *testing.T) {
	opts, _ := moduleEffectSetup(t, "module-browser-on")
	calls := 0
	opts.BrowserTools = func(config.BrowserConfig, []string) ([]tool.Tool, func()) {
		calls++
		return nil, nil
	}
	selection := modules.LegacySelection()
	opts.Modules = &selection
	result, err := BuildRuntime(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(result.Controller.Close)
	if calls != 1 {
		t.Fatalf("browser provider called %d times, want 1", calls)
	}
}

func TestEffectTeamModuleDisabledDropsSeatAndTeamTools(t *testing.T) {
	opts, _ := moduleEffectSetup(t, "module-team-off")
	svc := team.New(team.Options{Store: teamroster.Store{Dir: t.TempDir()}})
	roster, err := svc.Bootstrap(t.Context(), "Chief", "Lead")
	if err != nil {
		t.Fatal(err)
	}
	seat := team.Seat{Service: svc, Ref: team.SeatRef{Agent: roster.Agents[0].ID}}
	opts.TeamSeat = seat
	opts.Modules = selectionWith(modules.Team)
	result, err := BuildRuntime(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(result.Controller.Close)
	if result.Controller.BoundTeamSeat() != nil {
		t.Fatal("team seat bound while team module disabled")
	}
	for _, entry := range result.Controller.AllToolContractEntries() {
		if strings.HasPrefix(entry.Name, "team_") {
			t.Fatalf("team tool %q registered while team module disabled", entry.Name)
		}
	}
}

type browserCallProvider struct {
	mu    sync.Mutex
	calls int
}

func (p *browserCallProvider) Name() string { return "module-browser-call" }

func (p *browserCallProvider) Stream(_ context.Context, _ provider.Request) (<-chan provider.Chunk, error) {
	p.mu.Lock()
	call := p.calls
	p.calls++
	p.mu.Unlock()
	var chunks []provider.Chunk
	if call == 0 {
		chunks = []provider.Chunk{{Type: provider.ChunkToolCall, ToolCall: &provider.ToolCall{ID: "browser-1", Name: "browser_tabs", Arguments: "{}"}}}
	} else {
		chunks = []provider.Chunk{{Type: provider.ChunkText, Text: "done"}, {Type: provider.ChunkDone}}
	}
	ch := make(chan provider.Chunk, len(chunks))
	for _, c := range chunks {
		ch <- c
	}
	close(ch)
	return ch, nil
}

func TestEffectBrowserModuleDisabledNeverLaunchesConfiguredChrome(t *testing.T) {
	isolateConfigHome(t)
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	t.Setenv("DEEPZORA_CACHE_HOME", t.TempDir())
	fenceBootTestHistoryCatalog(t)
	root := robustTempDir(t)
	marker := filepath.Join(t.TempDir(), "chrome-launched")
	script := filepath.Join(t.TempDir(), "fake-chrome")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, home, "config.toml", "[browser]\nenabled = true\nchrome_path = \""+script+"\"\n")
	rec := &browserCallProvider{}
	provider.Register("module-browser-call", func(provider.Config) (provider.Provider, error) { return rec, nil })
	writeFile(t, root, "deepzora.toml", `
default_model = "test-model"
[environment]
enabled = false
[[providers]]
name = "test-model"
kind = "module-browser-call"
models = ["x"]
`)
	approveWorkspace(t, root)
	opts := withTestSession(t, Options{WorkspaceRoot: root, SessionDir: filepath.Join(root, "sessions"), Sink: event.Discard, BrowserTools: browserhost.Provider(nil), Modules: selectionWith(modules.Browser)})
	result, err := BuildRuntime(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(result.Controller.Close)
	_ = result.Controller.Run(t.Context(), "list browser tabs")
	rec.mu.Lock()
	calls := rec.calls
	rec.mu.Unlock()
	if calls == 0 {
		t.Fatal("session did not call provider")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("external Chrome was launched with browser module disabled: err=%v", err)
	}
}
