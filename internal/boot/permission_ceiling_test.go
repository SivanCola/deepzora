package boot

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/tool"
	"os"
	"path/filepath"
)

type ceilingStubTool struct{ name string }

func (t ceilingStubTool) Name() string                                             { return t.name }
func (t ceilingStubTool) Description() string                                      { return t.name }
func (t ceilingStubTool) Schema() json.RawMessage                                  { return json.RawMessage(`{"type":"object"}`) }
func (t ceilingStubTool) Execute(context.Context, json.RawMessage) (string, error) { return "ok", nil }
func (t ceilingStubTool) ReadOnly() bool                                           { return true }

func TestPresetCeilingAndModuleLayersIntersect(t *testing.T) {
	preset := agentpreset.Preset{ID: "layers", Tools: []string{"read_*", "write_file", "code_index", "mcp:docs"}}
	reg := tool.NewRegistry()
	applyAgentPresetTools(preset, reg)
	reg.RestrictAdmission(agentpreset.ToolCeilingAdmission([]string{"read_*", "bash", "code_index", "mcp:docs", "mcp:other"}, plugin.ToolPrefix))
	for _, name := range []string{
		"read_file", "write_file", "bash", "code_index",
		"mcp__docs__search", "mcp__docs__delete", "mcp__other__fetch",
	} {
		reg.Add(ceilingStubTool{name: name})
	}
	// A disabled coding module removes its dedicated tool after admission.
	reg.Remove("code_index")
	for name, want := range map[string]bool{
		"read_file":         true,
		"write_file":        false, // outside application ceiling
		"bash":              false, // outside session preset
		"code_index":        false, // removed by disabled coding module
		"mcp__docs__search": true,  // allowed by preset and ceiling
		"mcp__docs__delete": true,
		"mcp__other__fetch": false, // outside session preset
	} {
		if _, ok := reg.Get(name); ok != want {
			t.Errorf("Get(%q) admitted=%v, want %v", name, ok, want)
		}
	}
	// Admission reflects preset ∩ ceiling; module removal is an additional
	// registration layer that suppresses code_index without widening admission.
	for name, want := range map[string]bool{
		"read_file":         true,
		"write_file":        false,
		"bash":              false,
		"code_index":        true,
		"mcp__docs__search": true,
		"mcp__other__fetch": false,
	} {
		if reg.Admitted(name) != want {
			t.Errorf("Admitted(%q)=%v, want %v", name, reg.Admitted(name), want)
		}
	}
	if !preset.AdmitsMCPServer("docs") || preset.AdmitsMCPServer("other") {
		t.Fatal("MCP server admission did not follow the intersect")
	}
	combined := effectiveMCPServerAdmission(preset, []string{"read_*", "bash", "code_index", "mcp:docs", "mcp:other"})
	if combined == nil || !combined("docs") || combined("other") {
		t.Fatal("combined server admission did not follow the preset/ceiling intersect")
	}
}

func TestEffectiveMCPServerAdmissionIntersectsPresetAndCeiling(t *testing.T) {
	docsOnly := agentpreset.Preset{ID: "docs-only", Tools: []string{"read_file", "mcp:docs"}}
	cases := []struct {
		name    string
		preset  agentpreset.Preset
		ceiling []string
		wantNil bool
		want    map[string]bool
	}{
		{
			name:    "unrestricted preset and nil ceiling stay open",
			preset:  agentpreset.Default(),
			ceiling: nil,
			wantNil: true,
		},
		{
			name:   "preset only narrows servers",
			preset: docsOnly,
			want:   map[string]bool{"docs": true, "other": false},
		},
		{
			name:    "ceiling only narrows unrestricted preset",
			preset:  agentpreset.Default(),
			ceiling: []string{"read_file", "mcp:docs"},
			want:    map[string]bool{"docs": true, "other": false},
		},
		{
			name:    "preset and ceiling both allow the server",
			preset:  docsOnly,
			ceiling: []string{"mcp:docs", "mcp:other"},
			want:    map[string]bool{"docs": true, "other": false},
		},
		{
			name:    "disjoint preset and ceiling deny both",
			preset:  docsOnly,
			ceiling: []string{"mcp:other"},
			want:    map[string]bool{"docs": false, "other": false},
		},
		{
			name:    "ceiling wildcard still respects preset",
			preset:  docsOnly,
			ceiling: []string{"mcp:*"},
			want:    map[string]bool{"docs": true, "other": false},
		},
		{
			name:    "exact ceiling tool entry admits its server",
			preset:  agentpreset.Default(),
			ceiling: []string{"mcp__docs__search"},
			want:    map[string]bool{"docs": true, "other": false},
		},
		{
			name:    "builtin-only ceiling admits no mcp server",
			preset:  agentpreset.Default(),
			ceiling: []string{"read_file", "use_capability"},
			want:    map[string]bool{"docs": false, "other": false},
		},
		{
			name:    "empty ceiling admits no mcp server",
			preset:  agentpreset.Default(),
			ceiling: []string{},
			want:    map[string]bool{"docs": false, "other": false},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			admit := effectiveMCPServerAdmission(tc.preset, tc.ceiling)
			if tc.wantNil {
				if admit != nil {
					t.Fatal("expected unrestricted admission (nil predicate)")
				}
				return
			}
			if admit == nil {
				t.Fatal("expected a restricted admission predicate")
			}
			for server, want := range tc.want {
				if got := admit(server); got != want {
					t.Errorf("admit(%q) = %v, want %v", server, got, want)
				}
			}
		})
	}
}

func TestApplicationCeilingSurvivesMissingPresetFallback(t *testing.T) {
	reg := tool.NewRegistry()
	// A recorded preset whose definition disappeared resolves to the default
	// agent (unrestricted tools) unless an application ceiling caps it.
	applyAgentPresetTools(agentpreset.Missing("removed-preset"), reg)
	reg.RestrictAdmission(agentpreset.ToolCeilingAdmission([]string{"read_file", "write_file"}, plugin.ToolPrefix))
	for _, name := range []string{"read_file", "write_file", "bash", "pwsh"} {
		reg.Add(ceilingStubTool{name: name})
	}
	if _, ok := reg.Get("read_file"); !ok {
		t.Fatal("read_file should be admitted by both ceiling and missing-preset fallback")
	}
	if _, ok := reg.Get("write_file"); !ok {
		t.Fatal("write_file should be admitted by the ceiling")
	}
	for _, denied := range []string{"bash", "pwsh"} {
		if _, ok := reg.Get(denied); ok {
			t.Fatalf("missing preset regained %q outside the application ceiling", denied)
		}
	}
}

func TestForbidReadRootsUsesInstancePolicyWithoutGlobalBotRegistration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	cfg := config.Default()
	policy := &secrets.Policy{}
	botDir := filepath.Join(home, "bot-channels")
	if err := os.MkdirAll(botDir, 0o700); err != nil {
		t.Fatal(err)
	}
	policy.AddHostSecretPaths(botDir)
	roots := runtimeForbidReadRootsForInstance(cfg, home, "linux", policy)
	realBot, err := filepath.EvalSymlinks(botDir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, root := range roots {
		if root == realBot {
			found = true
		}
	}
	if !found {
		t.Fatalf("instance forbid roots %v do not include instance bot path %q", roots, botDir)
	}
}
