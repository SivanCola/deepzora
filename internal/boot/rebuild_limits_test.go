package boot

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
)

func TestInheritRuntimeLimitsPreservesExplicitEmptyAndLookup(t *testing.T) {
	lookup := func(string) string { return "/bin/sh" }
	ctrl := control.New(control.Options{
		Sink: event.Discard,
		Limits: control.RuntimeLimits{
			ToolCeiling:     []string{},
			HasToolCeiling:  true,
			BuiltinTools:    []string{},
			HasBuiltinTools: true,
			LookupEnv:       lookup,
		},
	})
	t.Cleanup(ctrl.Close)

	var opts Options
	inheritRuntimeLimits(ctrl, &opts)
	if opts.ToolCeiling == nil || len(opts.ToolCeiling) != 0 {
		t.Fatalf("ToolCeiling = %#v, want non-nil empty ceiling", opts.ToolCeiling)
	}
	if opts.BuiltinTools == nil || len(opts.BuiltinTools.Enabled) != 0 {
		t.Fatalf("BuiltinTools = %#v, want explicit empty selection", opts.BuiltinTools)
	}
	if opts.LookupEnv == nil || opts.LookupEnv("SHELL") != "/bin/sh" {
		t.Fatal("LookupEnv was not carried across rebuild")
	}

	explicit := Options{ToolCeiling: []string{"read_file"}}
	inheritRuntimeLimits(ctrl, &explicit)
	if len(explicit.ToolCeiling) != 1 || explicit.ToolCeiling[0] != "read_file" {
		t.Fatalf("explicit rebuild ceiling was overwritten: %#v", explicit.ToolCeiling)
	}
}
