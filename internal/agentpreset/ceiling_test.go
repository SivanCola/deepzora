package agentpreset

import "testing"

func TestToolCeilingAdmissionIsStrict(t *testing.T) {
	admit := ToolCeilingAdmission([]string{"read_file", "mcp:docs"}, func(server string) string {
		return "mcp__" + server + "__"
	})
	for name, want := range map[string]bool{
		"read_file":         true,
		"write_file":        false,
		"use_capability":    false,
		"mcp__docs__search": true,
		"mcp__other__read":  false,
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

func TestToolCeilingAdmitsMCPServerIsStrict(t *testing.T) {
	prefix := func(server string) string { return "mcp__" + server + "__" }
	admit := ToolCeilingAdmitsMCPServer([]string{"read_file", "read_*", "mcp:docs", "mcp__notes__search"}, prefix)
	for server, want := range map[string]bool{
		"docs":  true,
		"notes": true, // an exact mcp__<server>__<tool> entry admits its server for discovery
		"other": false,
		"":      false,
	} {
		if got := admit(server); got != want {
			t.Errorf("admit(%q) = %v, want %v", server, got, want)
		}
	}
	if !admit(" docs ") {
		t.Error("server name with surrounding spaces must match mcp:docs")
	}
	// A glob never widens MCP admission, matching ToolCeilingAdmission which
	// skips patterns for mcp__ tool names.
	glob := ToolCeilingAdmitsMCPServer([]string{"mcp__docs__*"}, prefix)
	if glob("docs") || ToolCeilingAdmission([]string{"mcp__docs__*"}, prefix)("mcp__docs__search") {
		t.Fatal("glob entry must not admit an MCP server or tool")
	}
	if all := ToolCeilingAdmitsMCPServer([]string{"mcp:*"}, prefix); !all("docs") || !all("other") {
		t.Fatal("mcp:* must admit every server")
	}
	empty := ToolCeilingAdmitsMCPServer([]string{}, prefix)
	if empty("docs") {
		t.Fatal("an empty ceiling must admit no MCP server")
	}
	// The same mcpPrefix callback used for tools maps a raw server name to the
	// canonical namespace, so sanitized names still match their mcp:<server> entry.
	sanitized := ToolCeilingAdmitsMCPServer([]string{"mcp:docs!"}, func(server string) string {
		if server == "docs!" {
			return "mcp__docs_abc123__"
		}
		return "mcp__" + server + "__"
	})
	if !sanitized("docs!") {
		t.Fatal("mcp:<server> must admit through the canonical tool prefix")
	}
}
