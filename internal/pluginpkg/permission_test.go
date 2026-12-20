package pluginpkg

import "testing"

func TestPermissionTierClassifiesDeclarations(t *testing.T) {
	cases := []struct {
		name     string
		manifest Manifest
		want     PermissionTier
	}{
		{name: "empty", manifest: Manifest{}, want: PermissionBasic},
		{name: "themes prompts skills", manifest: Manifest{
			Skills: []string{"skills"}, Prompts: []string{"prompts"}, Themes: []string{"themes/*.deepzora-theme"},
			Commands: []string{"commands"},
		}, want: PermissionBasic},
		{name: "remote http mcp", manifest: Manifest{
			MCPServers: map[string]MCPServer{"remote": {Type: "http", URL: "https://example.invalid/mcp"}},
		}, want: PermissionRestricted},
		{name: "context file hook", manifest: Manifest{
			Hooks: map[string][]Hook{"SessionStart": {{ContextFile: "CLAUDE.md"}}},
		}, want: PermissionRestricted},
		{name: "command hook", manifest: Manifest{
			Hooks: map[string][]Hook{"Stop": {{Command: "echo done"}}},
		}, want: PermissionFullTrust},
		{name: "local stdio mcp default type", manifest: Manifest{
			MCPServers: map[string]MCPServer{"local": {Command: "/bin/tool"}},
		}, want: PermissionFullTrust},
		{name: "runtime", manifest: Manifest{
			Runtime: &RuntimeSpec{Command: "/bin/runtime"},
		}, want: PermissionFullTrust},
		{name: "highest tier wins", manifest: Manifest{
			Prompts: []string{"prompts"},
			MCPServers: map[string]MCPServer{
				"remote": {Type: "http", URL: "https://example.invalid/mcp"},
				"local":  {Type: "http", Command: "/ignored/by/http"},
				"stdio":  {Type: "stdio", Command: "/bin/tool"},
			},
			Hooks: map[string][]Hook{"Stop": {{ContextFile: "CONTEXT.md"}}},
		}, want: PermissionFullTrust},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pkg := Package{Manifest: tc.manifest}
			if got := pkg.PermissionTier(); got != tc.want {
				t.Fatalf("PermissionTier = %q, want %q", got, tc.want)
			}
			if got := tc.manifest.PermissionTier().String(); got != string(tc.want) {
				t.Fatalf("String = %q, want %q", got, tc.want)
			}
		})
	}
}
