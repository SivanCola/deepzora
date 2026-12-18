package tool

import (
	"context"
	"encoding/json"
	"testing"
)

type admissionStubTool struct{ name string }

func (t admissionStubTool) Name() string            { return t.name }
func (t admissionStubTool) Description() string     { return t.name }
func (t admissionStubTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (t admissionStubTool) ReadOnly() bool          { return false }
func (t admissionStubTool) Execute(context.Context, json.RawMessage) (string, error) {
	return "ran", nil
}

func TestAdmissionIsRecheckedAtExecutionLookup(t *testing.T) {
	allowed := true
	reg := NewRegistry()
	reg.SetAdmission(func(name string) bool { return allowed || name != "blocked_later" })
	reg.Add(admissionStubTool{name: "blocked_later"})
	if _, ok := reg.Get("blocked_later"); !ok {
		t.Fatal("tool should be registered while admitted")
	}
	allowed = false
	if _, ok := reg.Get("blocked_later"); ok {
		t.Fatal("Get returned a tool after admission began refusing it")
	}
	if resolved, canonical, _ := reg.ResolveCall("blocked_later"); resolved != nil || canonical != "" {
		t.Fatalf("ResolveCall returned %v/%q after admission refused it", resolved, canonical)
	}
}

func TestRestrictAdmissionIntersectsWithExistingAdmission(t *testing.T) {
	reg := NewRegistry()
	reg.SetAdmission(func(name string) bool { return name != "blocked_by_preset" })
	for _, name := range []string{"read_file", "write_file", "blocked_by_preset"} {
		reg.Add(admissionStubTool{name: name})
	}
	reg.RestrictAdmission(func(name string) bool { return name == "read_file" || name == "blocked_by_preset" })
	if _, ok := reg.Get("read_file"); !ok {
		t.Fatal("ceiling should keep an allowed tool")
	}
	for _, denied := range []string{"write_file", "blocked_by_preset"} {
		if _, ok := reg.Get(denied); ok {
			t.Fatalf("combined admission admitted %q", denied)
		}
	}
	// A later preset cannot widen the application ceiling.
	reg.SetAdmission(func(string) bool { return true })
	if _, ok := reg.Get("write_file"); ok {
		t.Fatal("SetAdmission must not remove tools dropped by a ceiling")
	}
}

func TestAdmissionRejectsToolsDiscoveredAfterCeiling(t *testing.T) {
	reg := NewRegistry()
	reg.RestrictAdmission(func(name string) bool { return name == "read_file" })
	reg.Add(admissionStubTool{name: "read_file"})
	reg.Add(admissionStubTool{name: "mcp__docs__search"})
	if _, ok := reg.Get("read_file"); !ok {
		t.Fatal("admitted tool registered after ceiling was dropped")
	}
	if _, ok := reg.Get("mcp__docs__search"); ok {
		t.Fatal("tool discovered after ceiling was admitted")
	}
}
