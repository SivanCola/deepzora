package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/provider"
)

const tryPolicyProbeKind = "desktop-try-policy-probe"

var tryPolicyProbe = &tryPolicyProbeProvider{}

func init() {
	provider.Register(tryPolicyProbeKind, func(provider.Config) (provider.Provider, error) {
		return tryPolicyProbe, nil
	})
}

type tryPolicyProbeProvider struct {
	mu    sync.Mutex
	tools []string
}

func (p *tryPolicyProbeProvider) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tools = nil
}

func (p *tryPolicyProbeProvider) toolNames() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.tools...)
}

func (p *tryPolicyProbeProvider) Name() string { return tryPolicyProbeKind }

func (p *tryPolicyProbeProvider) Stream(_ context.Context, req provider.Request) (<-chan provider.Chunk, error) {
	p.mu.Lock()
	p.tools = p.tools[:0]
	for _, schema := range req.Tools {
		p.tools = append(p.tools, schema.Name)
	}
	p.mu.Unlock()
	chunks := []provider.Chunk{{Type: provider.ChunkText, Text: "ok"}, {Type: provider.ChunkDone}}
	ch := make(chan provider.Chunk, len(chunks))
	for _, chunk := range chunks {
		ch <- chunk
	}
	close(ch)
	return ch, nil
}

// tryLimitsController satisfies the optional RuntimeLimits accessor without
// constructing a live session runtime; the settings preview only consults the
// application-wide limits.
type tryLimitsController struct {
	control.SessionAPI
	limits control.RuntimeLimits
}

func (c tryLimitsController) RuntimeLimits() control.RuntimeLimits { return c.limits }

func tryPolicyWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "deepzora.toml"), []byte(`
default_model = "tryer/try-model"
[tools]
enabled = ["read_file", "code_index"]

[[providers]]
name = "tryer"
kind = "`+tryPolicyProbeKind+`"
models = ["try-model"]
default = "try-model"
base_url = "http://127.0.0.1:1"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	approveWorkspace(t, root)
	return root
}

func TestTrySubagentToolRegistryHonorsConfiguredToolsAndCodingModule(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default()
	cfg.Tools.Enabled = []string{"read_file"}
	reg := trySubagentWorkspaceToolRegistryWith(cfg, root, modules.LegacySelection(), control.RuntimeLimits{})
	if _, ok := reg.Get("read_file"); !ok {
		t.Fatalf("configured read_file missing: %v", reg.Names())
	}
	for _, excluded := range []string{"bash", "pwsh", "ls", "web_fetch", "code_index"} {
		if _, ok := reg.Get(excluded); ok {
			t.Fatalf("tool %q outside [tools].enabled was registered: %v", excluded, reg.Names())
		}
	}

	all := trySubagentWorkspaceToolRegistryWith(config.Default(), root, modules.LegacySelection(), control.RuntimeLimits{})
	if _, ok := all.Get("code_index"); !ok {
		t.Fatalf("coding-enabled registry lost code_index: %v", all.Names())
	}
	disabled := trySubagentWorkspaceToolRegistryWith(config.Default(), root, modules.LegacySelection().WithEnabled(modules.Coding, false), control.RuntimeLimits{})
	for _, excluded := range []string{"code_index", "delete_symbol"} {
		if _, ok := disabled.Get(excluded); ok {
			t.Fatalf("coding-disabled registry kept %q: %v", excluded, disabled.Names())
		}
	}
	if _, ok := disabled.Get("read_file"); !ok {
		t.Fatalf("coding-disabled registry lost general tools: %v", disabled.Names())
	}
}

func TestTrySubagentToolRegistryHonorsRunTimeLimits(t *testing.T) {
	root := t.TempDir()
	limits := control.RuntimeLimits{HasToolCeiling: true, ToolCeiling: []string{"read_file"}}
	reg := trySubagentWorkspaceToolRegistryWith(config.Default(), root, modules.LegacySelection(), limits)
	if _, ok := reg.Get("read_file"); !ok {
		t.Fatalf("ceiling-admitted read_file missing: %v", reg.Names())
	}
	for _, excluded := range []string{"bash", "ls", "code_index"} {
		if _, ok := reg.Get(excluded); ok {
			t.Fatalf("tool %q outside the application ceiling was registered: %v", excluded, reg.Names())
		}
	}

	empty := trySubagentWorkspaceToolRegistryWith(config.Default(), root, modules.LegacySelection(), control.RuntimeLimits{HasBuiltinTools: true})
	if empty.Len() != 0 {
		t.Fatalf("explicit empty built-in selection registered tools: %v", empty.Names())
	}
	selected := trySubagentWorkspaceToolRegistryWith(config.Default(), root, modules.LegacySelection(), control.RuntimeLimits{HasBuiltinTools: true, BuiltinTools: []string{"read_file"}})
	if selected.Len() != 1 {
		t.Fatalf("explicit built-in selection = %v, want only read_file", selected.Names())
	}
}

func TestAvailableSubagentToolsHonorsConfigModuleAndCeiling(t *testing.T) {
	isolateDesktopUserDirs(t)
	root := tryPolicyWorkspace(t)
	userCfg := config.LoadForEdit(config.UserConfigPath())
	coding := false
	userCfg.Modules.Coding = &coding
	if err := userCfg.SaveTo(config.UserConfigPath()); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.tabs = map[string]*WorkspaceTab{"test": {ID: "test", Scope: "project", WorkspaceRoot: root, Ready: true}}
	a.activeTabID = "test"
	names := map[string]bool{}
	for _, view := range a.AvailableSubagentTools() {
		names[view.Name] = true
	}
	if !names["read_file"] {
		t.Fatalf("AvailableSubagentTools missing read_file: %v", names)
	}
	for _, excluded := range []string{"bash", "ls", "web_fetch", "write_file", "code_index", "delete_symbol"} {
		if names[excluded] {
			t.Fatalf("AvailableSubagentTools exposed excluded tool %q: %v", excluded, names)
		}
	}

	ceiling := NewApp()
	ceiling.tabs = map[string]*WorkspaceTab{"test": {
		ID: "test", Scope: "project", WorkspaceRoot: root, Ready: true,
		Ctrl: tryLimitsController{limits: control.RuntimeLimits{HasToolCeiling: true, ToolCeiling: []string{"read_file"}}},
	}}
	ceiling.activeTabID = "test"
	list := ceiling.AvailableSubagentTools()
	if len(list) != 1 || list[0].Name != "read_file" {
		t.Fatalf("ceiling AvailableSubagentTools = %+v, want only read_file", list)
	}

	empty := NewApp()
	empty.tabs = map[string]*WorkspaceTab{"test": {
		ID: "test", Scope: "project", WorkspaceRoot: root, Ready: true,
		Ctrl: tryLimitsController{limits: control.RuntimeLimits{HasBuiltinTools: true}},
	}}
	empty.activeTabID = "test"
	if list := empty.AvailableSubagentTools(); len(list) != 0 {
		t.Fatalf("explicit empty built-in selection AvailableSubagentTools = %+v, want empty", list)
	}
}

func TestTrySubagentProfileHonorsConfiguredToolsAndCodingModule(t *testing.T) {
	isolateDesktopUserDirs(t)
	root := tryPolicyWorkspace(t)
	userCfg := config.LoadForEdit(config.UserConfigPath())
	coding := false
	userCfg.Modules.Coding = &coding
	if err := userCfg.SaveTo(config.UserConfigPath()); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.tabs = map[string]*WorkspaceTab{"test": {ID: "test", Scope: "project", WorkspaceRoot: root, Ready: true}}
	a.activeTabID = "test"
	tryPolicyProbe.reset()
	if _, err := a.TrySubagentProfile(SubagentProfileInput{
		SystemPrompt: "be helpful",
		AllowedTools: []string{"read_file", "code_index", "bash"},
	}, "inspect the workspace"); err != nil {
		t.Fatalf("TrySubagentProfile: %v", err)
	}
	names := tryPolicyProbe.toolNames()
	if !strings.Contains(strings.Join(names, ","), "read_file") {
		t.Fatalf("provider tools = %v, want read_file", names)
	}
	for _, excluded := range []string{"bash", "code_index", "write_file", "ls"} {
		for _, got := range names {
			if got == excluded {
				t.Fatalf("provider tools = %v, unexpected %q", names, excluded)
			}
		}
	}
}

func TestTrySubagentProfileHonorsActiveInstanceToolCeiling(t *testing.T) {
	isolateDesktopUserDirs(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "deepzora.toml"), []byte(`
default_model = "tryer/try-model"

[[providers]]
name = "tryer"
kind = "`+tryPolicyProbeKind+`"
models = ["try-model"]
default = "try-model"
base_url = "http://127.0.0.1:1"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	approveWorkspace(t, root)
	a := NewApp()
	a.tabs = map[string]*WorkspaceTab{"test": {ID: "test", Scope: "project", WorkspaceRoot: root, Ready: true, Ctrl: tryLimitsController{limits: control.RuntimeLimits{HasToolCeiling: true, ToolCeiling: []string{"read_file"}}}}}
	a.activeTabID = "test"
	tryPolicyProbe.reset()
	if _, err := a.TrySubagentProfile(SubagentProfileInput{
		SystemPrompt: "be helpful",
		AllowedTools: []string{"read_file", "bash", "code_index"},
	}, "inspect the workspace"); err != nil {
		t.Fatalf("TrySubagentProfile: %v", err)
	}
	names := tryPolicyProbe.toolNames()
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "read_file") {
		t.Fatalf("provider tools = %v, want read_file", names)
	}
	for _, got := range names {
		if got != "read_file" {
			t.Fatalf("provider tools = %v, ceiling admits only read_file", names)
		}
	}
}
