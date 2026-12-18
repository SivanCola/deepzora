package tool

import (
	"context"
	"encoding/json"
	"testing"
)

type admissionStubTool struct{ name string }

func (t admissionStubTool) Name() string                                              { return t.name }
func (t admissionStubTool) Description() string                                       { return t.name }
func (t admissionStubTool) Schema() json.RawMessage                                   { return json.RawMessage(`{"type":"object"}`) }
func (t admissionStubTool) ReadOnly() bool                                            { return false }
func (t admissionStubTool) Execute(context.Context, json.RawMessage) (string, error) { return "ran", nil }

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
