package agentpreset

import "testing"

func TestToolCeilingAdmissionIsStrict(t *testing.T) {
	admit := ToolCeilingAdmission([]string{"read_file", "mcp:docs"}, func(server string) string {
		return "mcp__" + server + "__"
	})
	for name, want := range map[string]bool{
		"read_file":        true,
		"write_file":       false,
		"use_capability":   false,
		"mcp__docs__search": true,
		"mcp__other__read": false,
	} {
		if got := admit(name); got != want {
			t.Fatalf("admit(%q) = %v, want %v", name, got, want)
		}
	}
	empty := ToolCeilingAdmission([]string{}, nil)
	if empty("read_file") || empty("use_capability") {
		t.Fatal("an empty ceiling must admit no tools")
	}
}
