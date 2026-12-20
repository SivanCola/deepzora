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

func TestInstalledPluginAuthorizationCoversTiers(t *testing.T) {
	legacy := InstalledPlugin{}
	if legacy.AuthorizedPermissionTier() != "" || legacy.AuthorizationCovers(PermissionBasic) {
		t.Fatal("unrecorded authorization must not cover any tier")
	}
	basic := InstalledPlugin{AuthorizedTier: "basic"}
	if !basic.AuthorizationCovers(PermissionBasic) || basic.AuthorizationCovers(PermissionRestricted) || basic.AuthorizationCovers(PermissionFullTrust) {
		t.Fatal("basic authorization must cover only basic")
	}
	restricted := InstalledPlugin{AuthorizedTier: "restricted"}
	if !restricted.AuthorizationCovers(PermissionBasic) || !restricted.AuthorizationCovers(PermissionRestricted) || restricted.AuthorizationCovers(PermissionFullTrust) {
		t.Fatal("restricted authorization must cover basic and restricted only")
	}
	full := InstalledPlugin{AuthorizedTier: "full_trust"}
	if !full.AuthorizationCovers(PermissionFullTrust) || !full.AuthorizationCovers(PermissionRestricted) || !full.AuthorizationCovers(PermissionBasic) {
		t.Fatal("full_trust authorization must cover all tiers")
	}
	unknown := InstalledPlugin{AuthorizedTier: "bogus"}
	if unknown.AuthorizedPermissionTier() != "" || unknown.AuthorizationCovers(PermissionBasic) {
		t.Fatal("unknown authorization tier must not cover anything")
	}
	runtimePkg := Package{Manifest: Manifest{Runtime: &RuntimeSpec{Command: "/bin/runtime"}}}
	if runtimePkg.AuthorizationSatisfiedBy(restricted) || !runtimePkg.AuthorizationSatisfiedBy(full) {
		t.Fatal("runtime package authorization check disagrees with tier coverage")
	}
	if !(InstalledPackage{Installed: InstalledPlugin{}, Package: runtimePkg}).AuthorizationSatisfied() {
		t.Fatal("legacy unrecorded authorization must remain loadable")
	}
	if (InstalledPackage{Installed: InstalledPlugin{AuthorizedTier: "basic"}, Package: runtimePkg}).AuthorizationSatisfied() {
		t.Fatal("recorded basic authorization must not load a runtime package")
	}
	if !(InstalledPackage{Installed: InstalledPlugin{AuthorizedTier: "full_trust"}, Package: runtimePkg}).AuthorizationSatisfied() {
		t.Fatal("recorded full_trust authorization must load a runtime package")
	}
	if (InstalledPackage{Installed: InstalledPlugin{AuthorizedTier: "bogus"}, Package: Package{}}).AuthorizationSatisfied() {
		t.Fatal("non-empty unknown authorization must fail closed")
	}
}
