package boot

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/tool"
)

type ceilingStubTool struct{ name string }

func (t ceilingStubTool) Name() string                                             { return t.name }
func (t ceilingStubTool) Description() string                                      { return t.name }
func (t ceilingStubTool) Schema() json.RawMessage                                  { return json.RawMessage(`{"type":"object"}`) }
func (t ceilingStubTool) Execute(context.Context, json.RawMessage) (string, error) { return "ok", nil }
func (t ceilingStubTool) ReadOnly() bool                                           { return true }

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
