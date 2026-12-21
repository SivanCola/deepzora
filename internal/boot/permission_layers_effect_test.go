package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/modules"
)

// TestEffectExplicitEmptyBuiltinsAndCeilingExposeNoProviderTools verifies an
// explicit empty BuiltinToolSelection combined with an empty application
// ToolCeiling reaches the provider and controller tool surfaces as zero tools,
// never falling back to the legacy empty-means-all semantics.
func TestEffectExplicitEmptyBuiltinsAndCeilingExposeNoProviderTools(t *testing.T) {
	opts, rec := moduleEffectSetup(t, "module-empty-ceiling")
	opts.BuiltinTools = &BuiltinToolSelection{Enabled: []string{}}
	opts.ToolCeiling = []string{}
	result := buildPresetEffect(t, opts)
	if err := result.Controller.Run(t.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	reqs := rec.requests()
	if len(reqs) == 0 {
		t.Fatal("no provider request")
	}
	if names := toolNames(reqs[0]); len(names) != 0 {
		t.Fatalf("provider tools = %v, want none", names)
	}
	if entries := result.Controller.AllToolContractEntries(); len(entries) != 0 {
		t.Fatalf("registered tool entries = %v, want none", entries)
	}
}

// TestEffectCodingDisableCeilingAndCommandDenyIntersectAtShellEntry verifies
// the combined gates at a real Boot shell entry: disabling coding narrows the
// toolset, the application ceiling admits bash, and the explicit [permissions]
// deny rule still blocks the bash shell entry (RunShell, "!" and terminal).
func TestEffectCodingDisableCeilingAndCommandDenyIntersectAtShellEntry(t *testing.T) {
	opts, _ := moduleEffectSetup(t, "module-shell-deny")
	shellName := shellToolNameForTest()
	otherShell := "bash"
	if shellName == "bash" {
		otherShell = "pwsh"
	}
	configPath := filepath.Join(opts.WorkspaceRoot, "deepzora.toml")
	content, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	content = append(content, []byte("\n[permissions]\ndeny = [\""+shellName+"\"]\n")...)
	if err := os.WriteFile(configPath, content, 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Modules = selectionWith(modules.Coding)
	opts.ToolCeiling = []string{"read_file", "write_file", shellName, "use_capability"}
	result := buildPresetEffect(t, opts)
	registeredShell := false
	for _, entry := range result.Controller.AllToolContractEntries() {
		if entry.Name == shellName {
			registeredShell = true
			break
		}
	}
	if !registeredShell {
		t.Fatalf("%s was not registered under coding-disabled ceiling; deny check would be inconclusive", shellName)
	}
	if result.Controller.ShellEntryAllowed(shellName) {
		t.Fatalf("%s shell entry allowed despite [permissions] deny %s", shellName, shellName)
	}
	if result.Controller.ShellEntryAllowed(otherShell) {
		t.Fatalf("unadmitted %s shell entry allowed", otherShell)
	}
}

// TestEffectPresetCeilingAndModuleDisableIntersectAtProviderBoundary verifies
// the combined gates at the provider-visible boundary: session preset tools,
// application ToolCeiling and disabling the coding module only narrow the
// effective tool set. Coding tools removed by the module stay absent even when
// both the preset and ceiling list them, and web_search stays absent when the
// ceiling excludes it.
func TestEffectPresetCeilingAndModuleDisableIntersectAtProviderBoundary(t *testing.T) {
	opts, rec := moduleEffectSetup(t, "module-layers-ceiling")
	shellName := shellToolNameForTest()
	if _, err := agentpreset.Write(
		AgentPresetDirs(opts.WorkspaceRoot).Project,
		"layers",
		"---\ntools: [read_file, write_file, code_index, "+shellName+"]\n---\nLAYERS PERSONA",
	); err != nil {
		t.Fatal(err)
	}
	opts.AgentPreset = "layers"
	opts.Modules = selectionWith(modules.Coding)
	opts.ToolCeiling = []string{"read_file", "write_file", shellName, "code_index", "use_capability"}
	result := buildPresetEffect(t, opts)
	if err := result.Controller.Run(t.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	reqs := rec.requests()
	if len(reqs) == 0 {
		t.Fatal("no provider request")
	}
	names := toolNames(reqs[0])
	for _, want := range []string{"read_file", "write_file", shellName, "use_capability"} {
		if !names[want] {
			t.Errorf("provider tools missing %q: %v", want, names)
		}
	}
	for _, banned := range []string{"code_index", "delete_symbol", "review", "security_review", "web_search"} {
		if names[banned] {
			t.Errorf("provider tools contain %q: %v", banned, names)
		}
	}
	for name := range names {
		if strings.HasPrefix(name, "lsp_") {
			t.Errorf("provider tools contain disabled coding tool %q", name)
		}
	}
	registered := map[string]bool{}
	for _, entry := range result.Controller.AllToolContractEntries() {
		registered[entry.Name] = true
	}
	for _, banned := range []string{"code_index", "delete_symbol", "review", "security_review", "web_search"} {
		if registered[banned] {
			t.Errorf("registered tools contain %q: %v", banned, registered)
		}
	}
	for _, want := range []string{"read_file", "write_file", shellName} {
		if !registered[want] {
			t.Errorf("registered tools missing %q: %v", want, registered)
		}
	}
}
