package tool

import (
	"context"
	"encoding/json"
	"testing"
)

type catalogStubTool string

func (t catalogStubTool) Name() string                                           { return string(t) }
func (catalogStubTool) Description() string                                      { return "stub" }
func (catalogStubTool) Schema() json.RawMessage                                  { return json.RawMessage(`{"type":"object"}`) }
func (catalogStubTool) Execute(context.Context, json.RawMessage) (string, error) { return "", nil }
func (catalogStubTool) ReadOnly() bool                                           { return true }

func TestCatalogCloneRemoveIsIsolated(t *testing.T) {
	clone := DefaultCatalog().Clone()
	if _, ok := clone.Lookup("read_file"); !ok {
		t.Fatal("clone lost default built-in")
	}
	if !clone.Remove("read_file") {
		t.Fatal("Remove(read_file) reported missing")
	}
	if _, ok := clone.Lookup("read_file"); ok {
		t.Fatal("removed built-in still present in clone")
	}
	if _, ok := DefaultCatalog().Lookup("read_file"); !ok {
		t.Fatal("clone removal mutated the default catalog")
	}
	custom := NewCatalog()
	custom.Register(catalogStubTool("custom_tool"))
	if _, ok := custom.Lookup("custom_tool"); !ok {
		t.Fatal("custom tool missing from catalog")
	}
	if _, ok := DefaultCatalog().Lookup("custom_tool"); ok {
		t.Fatal("custom catalog leaked into default catalog")
	}
}
