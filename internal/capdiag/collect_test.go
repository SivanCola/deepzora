package capdiag_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/capdiag"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestCollectStaticNoNetworkSideEffects(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DEEPZORA_HOME", filepath.Join(home, ".deepzora"))
	// Shadowed skill + missing description + command override.
	write(t, filepath.Join(root, ".deepzora", "skills", "demo", "SKILL.md"),
		"---\nname: demo\ndescription: project demo\n---\nbody\n")
	write(t, filepath.Join(home, ".deepzora", "skills", "demo", "SKILL.md"),
		"---\nname: demo\ndescription: global demo\n---\nbody\n")
	write(t, filepath.Join(root, ".deepzora", "skills", "nodesc", "SKILL.md"),
		"---\nname: nodesc\n---\nbody\n")
	write(t, filepath.Join(root, ".deepzora", "commands", "hi.md"),
		"---\ndescription: project hi\n---\nP $ARGUMENTS\n")
	write(t, filepath.Join(home, ".deepzora", "commands", "hi.md"),
		"---\ndescription: home hi\n---\nH $ARGUMENTS\n")

	// Project hooks load automatically.
	write(t, filepath.Join(root, ".deepzora", "settings.json"), `{
  "hooks": {
    "PreToolUse": [{"match": "(", "command": "echo bad"}, {"match": ".*", "command": "echo ok"}]
  }
}`)

	// MCP with missing command.
	write(t, filepath.Join(root, "deepzora.toml"), `
[[plugins]]
name = "broken"
type = "stdio"
command = "definitely-not-a-real-binary-xyzzy-deepzora"
auto_start = false
`)

	// Instruction file.
	write(t, filepath.Join(root, "AGENTS.md"), "# Agents\nUse go test.\n@../secret.md\n")

	r := capdiag.Collect(capdiag.Options{
		Root:            root,
		HomeDir:         home,
		DeepzoraHomeDir: filepath.Join(home, ".deepzora"),
		Live:            false,
	})

	if r.SchemaVersion != 1 {
		t.Fatalf("schema = %d", r.SchemaVersion)
	}
	if r.Live {
		t.Fatal("static mode must set live=false")
	}
	if len(r.MCP.Servers) != 1 {
		t.Fatalf("MCP servers = %+v, want one effective entry", r.MCP.Servers)
	}
	mcp := r.MCP.Servers[0]
	if !mcp.Effective || mcp.Source != "project_config" || mcp.SourcePath != "<workspace>/deepzora.toml" {
		t.Fatalf("effective MCP provenance = %+v", mcp)
	}
	// Missing convention dirs should not produce warnings.
	for _, is := range r.Issues {
		if strings.Contains(is.Message, "missing") && is.Subsystem == "skills" && is.Code != "skill.missing_description" {
			t.Fatalf("unexpected missing-dir issue: %+v", is)
		}
	}

	codes := map[string]bool{}
	for _, is := range r.Issues {
		codes[is.Code] = true
	}
	for _, want := range []string{
		"skill.shadowed", "skill.missing_description", "command.shadowed",
		"hook.invalid_matcher", "mcp.command_not_found", "instruction.import_outside_source",
	} {
		if !codes[want] {
			t.Fatalf("missing issue code %s in %+v", want, codes)
		}
	}

	// Path redaction: no raw home username paths.
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw) + capdiag.RenderText(r)
	if strings.Contains(text, home) {
		t.Fatalf("report leaked home path %q", home)
	}
	if strings.Contains(text, root) && !strings.Contains(text, "<workspace>") {
		// Root itself is rewritten to <workspace>; full root abs path must not appear.
		t.Fatalf("report leaked workspace abs path")
	}
	if strings.Contains(text, "token=") || strings.Contains(text, "Bearer ") {
		t.Fatal("report leaked secret-like material")
	}

	// Deterministic JSON round.
	j1, _ := capdiag.RenderJSON(r)
	r2 := capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: filepath.Join(home, ".deepzora"),
	})
	j2, _ := capdiag.RenderJSON(r2)
	if j1 != j2 {
		t.Fatal("JSON report not deterministic")
	}

	// Instructions listed.
	if len(r.Instructions.Docs) == 0 {
		t.Fatal("expected AGENTS.md in instructions")
	}
}

func TestCollectUsesExactDeepzoraHomeForGlobalHooks(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	deepzoraHome := filepath.Join(home, "AppData", "Roaming", "deepzora")
	write(t, filepath.Join(deepzoraHome, "settings.json"), `{
  "hooks": {
    "SessionStart": [{"command": "echo exact-home"}]
  }
}`)

	report := capdiag.Collect(capdiag.Options{
		Root:            root,
		HomeDir:         home,
		DeepzoraHomeDir: deepzoraHome,
	})
	if report.Summary.Hooks != 1 || len(report.Hooks.Entries) != 1 {
		t.Fatalf("hooks = %+v, summary = %+v", report.Hooks, report.Summary)
	}
	for _, source := range report.Hooks.Sources {
		if source.Scope == "global" {
			if source.Status != "ok" || source.HookCount != 1 {
				t.Fatalf("global hook source = %+v, want exact Deepzora home settings", source)
			}
			if source.Path != "<deepzora-home>/settings.json" && source.Path != "<deepzora-home>\\settings.json" {
				// displayPath uses ToSlash
				if !strings.Contains(source.Path, "<deepzora-home>") {
					t.Fatalf("global path = %q, want <deepzora-home> prefix", source.Path)
				}
			}
			return
		}
	}
	t.Fatal("global hook source not reported")
}

func TestMissingConventionDirsNoWarning(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DEEPZORA_HOME", filepath.Join(home, ".deepzora"))
	r := capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: filepath.Join(home, ".deepzora"),
	})
	if r.Issues == nil {
		t.Fatal("empty issues must be a non-nil slice for JSON consumers")
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"issues":[]`) {
		t.Fatalf("empty issues must marshal as [], got %s", raw)
	}
	for _, is := range r.Issues {
		if is.Severity == "warning" && strings.Contains(strings.ToLower(is.Message), "directory") {
			t.Fatalf("missing dir should not warn: %+v", is)
		}
	}
	// Roots may be missing; that is a normal status, not an issue.
	_ = r.Skills.Roots
}

func TestProjectHooksEnabledByDefault(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DEEPZORA_HOME", filepath.Join(home, ".deepzora"))
	write(t, filepath.Join(root, ".deepzora", "settings.json"), `{
  "hooks": {"Stop": [{"command": "echo done"}]}
}`)
	r := capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: filepath.Join(home, ".deepzora"),
	})

	if len(r.Hooks.Entries) != 1 || r.Hooks.Entries[0].Scope != "project" {
		t.Fatalf("project hook should be diagnosed as active by default: %+v", r.Hooks.Entries)
	}
}

func TestHasErrorSeverity(t *testing.T) {
	if capdiag.HasErrorSeverity(capdiag.Report{}) {
		t.Fatal("empty should be clean")
	}
	if !capdiag.HasErrorSeverity(capdiag.Report{Issues: []capdiag.Issue{{Severity: "error"}}}) {
		t.Fatal("error severity not detected")
	}
	if capdiag.HasErrorSeverity(capdiag.Report{Issues: []capdiag.Issue{{Severity: "warning"}}}) {
		t.Fatal("warning alone should not fail")
	}
}

func TestLoadForRootReadOnlyDoesNotRewriteTier(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DEEPZORA_HOME", filepath.Join(home, ".deepzora"))
	userCfg := filepath.Join(home, ".deepzora", "config.toml")
	if err := os.MkdirAll(filepath.Dir(userCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "[[plugins]]\nname = \"x\"\ncommand = \"echo\"\n"
	if err := os.WriteFile(userCfg, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: filepath.Join(home, ".deepzora"),
	})
	raw, err := os.ReadFile(userCfg)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != original {
		t.Fatalf("static diagnostics rewrote config file:\n got %q\nwant %q", raw, original)
	}
}

func TestUnknownHookEventIsReported(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DEEPZORA_HOME", filepath.Join(home, ".deepzora"))
	write(t, filepath.Join(root, ".deepzora", "settings.json"), `{
  "hooks": {
    "NotARealEvent": [{"command": "echo hi"}]
  }
}`)
	r := capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: filepath.Join(home, ".deepzora"),
	})
	found := false
	for _, is := range r.Issues {
		if is.Code == "hook.unknown_event" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected hook.unknown_event, issues=%+v", r.Issues)
	}
}

func TestCollectIgnoresMatchersOnNonToolHookEvents(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	deepzoraHome := filepath.Join(home, ".deepzora")
	t.Setenv("HOME", home)
	t.Setenv("DEEPZORA_HOME", deepzoraHome)
	write(t, filepath.Join(deepzoraHome, "settings.json"), `{
  "hooks": {
    "Stop": [{"match": "(", "command": "echo done"}]
  }
}`)

	r := capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: deepzoraHome,
	})
	if len(r.Hooks.Entries) != 1 {
		t.Fatalf("hook entries = %+v, want one Stop hook", r.Hooks.Entries)
	}
	for _, issue := range r.Issues {
		if issue.Code == "hook.invalid_matcher" {
			t.Fatalf("non-tool Stop matcher was reported invalid: %+v", issue)
		}
	}
}

func TestCollectRejectsNonRegularPluginContextFile(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	deepzoraHome := filepath.Join(home, ".deepzora")
	t.Setenv("HOME", home)
	t.Setenv("DEEPZORA_HOME", deepzoraHome)

	pluginRoot := filepath.Join(deepzoraHome, "plugins", "demo")
	write(t, filepath.Join(pluginRoot, pluginpkg.NativeManifest), `{
  "apiVersion": "deepzora.com/plugin/v2",
  "name": "demo",
  "contributes": {
    "hooks": {
      "SessionStart": [
        {
          "contextFile": "CLAUDE.md"
        }
      ]
    }
  }
}`)
	if err := os.MkdirAll(filepath.Join(pluginRoot, "CLAUDE.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := pluginpkg.Upsert(deepzoraHome, pluginpkg.InstalledPlugin{
		Name: "demo", Root: "plugins/demo", ManifestKind: "deepzora", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	r := capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: deepzoraHome,
	})
	for _, issue := range r.Issues {
		if issue.Code == "hook.missing_context_file" {
			return
		}
	}
	t.Fatalf("expected hook.missing_context_file for context directory, issues=%+v", r.Issues)
}

func TestPluginPackageCommandsAreReported(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	deepzoraHome := filepath.Join(home, ".deepzora")
	t.Setenv("HOME", home)
	t.Setenv("DEEPZORA_HOME", deepzoraHome)

	pluginRoot := filepath.Join(deepzoraHome, "plugins", "demo")
	write(t, filepath.Join(pluginRoot, pluginpkg.NativeManifest), `{
  "apiVersion": "deepzora.com/plugin/v2",
  "name": "demo",
  "contributes": {
    "commands": [
      "commands"
    ]
  }
}`)
	write(t, filepath.Join(pluginRoot, "commands", "ship.md"), "---\ndescription: ship it\n---\nShip $ARGUMENTS\n")
	if err := pluginpkg.Upsert(deepzoraHome, pluginpkg.InstalledPlugin{
		Name: "demo", Root: "plugins/demo", ManifestKind: "deepzora", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	r := capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: deepzoraHome,
	})
	if len(r.Plugins.Packages) != 1 {
		t.Fatalf("plugin packages = %+v, want demo", r.Plugins.Packages)
	}
	pkg := r.Plugins.Packages[0]
	if pkg.Commands != 1 {
		t.Fatalf("plugin commands = %d, want 1", pkg.Commands)
	}
	if r.Commands.Winners != 1 {
		t.Fatalf("command winners = %d, want plugin command", r.Commands.Winners)
	}
	if text := capdiag.RenderText(r); !strings.Contains(text, "commands=1") {
		t.Fatalf("text report omitted plugin commands:\n%s", text)
	}
}

func TestDisplayPathExternal(t *testing.T) {
	// External absolute path should not include user components in JSON.
	root := t.TempDir()
	home := t.TempDir()
	ext := filepath.Join(t.TempDir(), "secret-user-bin", "tool")
	write(t, filepath.Join(root, "deepzora.toml"), `
[[plugins]]
name = "ext"
type = "stdio"
command = "`+filepath.ToSlash(ext)+`"
`)
	// Create the binary so we don't also get command_not_found noise on path form.
	write(t, ext, "#!/bin/sh\n")
	if runtime.GOOS != "windows" {
		_ = os.Chmod(ext, 0o755)
	}
	r := capdiag.Collect(capdiag.Options{
		Root: root, HomeDir: home, DeepzoraHomeDir: filepath.Join(home, ".deepzora"),
	})
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "secret-user-bin") {
		// basename of command is "tool"; parent dir name must not appear.
		// displayPath uses base only for external: <external>/tool
		t.Fatalf("leaked external parent path: %s", raw)
	}
}

func TestCollectExplicitDeepzoraHomeScopesUserInstructions(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	t.Setenv("DEEPZORA_STATE_HOME", globalHome)
	write(t, filepath.Join(globalHome, "DEEPZORA.md"), "# global sentinel\n")
	deepzoraHome := filepath.Join(t.TempDir(), "instance-home")
	write(t, filepath.Join(deepzoraHome, "DEEPZORA.md"), "# instance instructions\n")
	report := capdiag.Collect(capdiag.Options{
		Root:            t.TempDir(),
		HomeDir:         t.TempDir(),
		DeepzoraHomeDir: deepzoraHome,
	})
	if len(report.Instructions.Docs) != 1 {
		t.Fatalf("instructions docs = %+v, want one instance doc", report.Instructions.Docs)
	}
	docPath := report.Instructions.Docs[0].Path
	if strings.Contains(docPath, globalHome) || !strings.Contains(docPath, "DEEPZORA.md") {
		t.Fatalf("instruction doc path = %q, read global home sentinel", docPath)
	}
}

func TestCollectExplicitDeepzoraHomeScopesCommands(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	t.Setenv("DEEPZORA_STATE_HOME", globalHome)
	write(t, filepath.Join(globalHome, "commands", "global-only.md"), "---\ndescription: global sentinel\n---\nG\n")
	deepzoraHome := filepath.Join(t.TempDir(), "instance-home")
	write(t, filepath.Join(deepzoraHome, "commands", "instance-only.md"), "---\ndescription: instance command\n---\nI\n")
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	write(t, filepath.Join(hostHome, ".claude", "commands", "host-only.md"), "---\ndescription: host sentinel\n---\nH\n")
	report := capdiag.Collect(capdiag.Options{
		Root:            t.TempDir(),
		HomeDir:         hostHome,
		DeepzoraHomeDir: deepzoraHome,
	})
	if len(report.Commands.Entries) != 1 || report.Commands.Entries[0].Name != "instance-only" {
		t.Fatalf("commands = %+v, want only instance command", report.Commands.Entries)
	}
}

func TestCollectExplicitDeepzoraHomeScopesConfigLoading(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	t.Setenv("DEEPZORA_STATE_HOME", globalHome)
	write(t, filepath.Join(globalHome, "config.toml"), "[[plugins]]\nname = \"global-sentinel\"\ntype = \"stdio\"\ncommand = \"/bin/true\"\nauto_start = false\n")
	deepzoraHome := filepath.Join(t.TempDir(), "instance-home")
	write(t, filepath.Join(deepzoraHome, "config.toml"), "[[plugins]]\nname = \"instance-sentinel\"\ntype = \"stdio\"\ncommand = \"/bin/true\"\nauto_start = false\n")
	report := capdiag.Collect(capdiag.Options{
		Root:            t.TempDir(),
		HomeDir:         t.TempDir(),
		DeepzoraHomeDir: deepzoraHome,
	})
	found := false
	for _, server := range report.MCP.Servers {
		switch server.Name {
		case "global-sentinel":
			t.Fatalf("explicit-home diagnostics read global config server: %+v", server)
		case "instance-sentinel":
			found = true
			if strings.Contains(server.SourcePath, globalHome) {
				t.Fatalf("explicit-home diagnostics leaked global source path: %+v", server)
			}
		}
	}
	if !found {
		t.Fatalf("explicit-home diagnostics missed instance config server: %+v", report.MCP.Servers)
	}
}

func TestCollectExplicitHomeScopesUserInstructions(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	t.Setenv("DEEPZORA_STATE_HOME", globalHome)
	write(t, filepath.Join(globalHome, "DEEPZORA.md"), "# global sentinel\n")
	home := t.TempDir()
	write(t, filepath.Join(home, ".deepzora", "DEEPZORA.md"), "# home instructions\n")
	report := capdiag.Collect(capdiag.Options{Root: t.TempDir(), HomeDir: home})
	if len(report.Instructions.Docs) != 1 {
		t.Fatalf("instructions docs = %+v, want one home doc", report.Instructions.Docs)
	}
	docPath := report.Instructions.Docs[0].Path
	if strings.Contains(docPath, globalHome) || !strings.Contains(docPath, "DEEPZORA.md") {
		t.Fatalf("instruction doc path = %q, read global sentinel", docPath)
	}
}

func TestCollectExplicitDeepzoraHomeScopesConventionSkills(t *testing.T) {
	hostHome := t.TempDir()
	write(t, filepath.Join(hostHome, ".claude", "skills", "host-only", "SKILL.md"), "---\nname: host-only\ndescription: host sentinel\n---\nbody\n")
	deepzoraHome := filepath.Join(t.TempDir(), "instance-home")
	write(t, filepath.Join(deepzoraHome, "skills", "instance-only", "SKILL.md"), "---\nname: instance-only\ndescription: instance skill\n---\nbody\n")
	report := capdiag.Collect(capdiag.Options{
		Root:            t.TempDir(),
		HomeDir:         hostHome,
		DeepzoraHomeDir: deepzoraHome,
	})
	found := false
	for _, entry := range report.Skills.Entries {
		switch entry.Name {
		case "host-only":
			t.Fatalf("explicit-home diagnostics read host convention skill: %+v", entry)
		case "instance-only":
			found = true
		}
	}
	if !found {
		t.Fatalf("explicit-home diagnostics missed instance skill: %+v", report.Skills.Entries)
	}
}

func TestCollectExplicitHomeRejectsTildeInstructionImports(t *testing.T) {
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	write(t, filepath.Join(hostHome, "secret.md"), "# host secret\n")
	root := t.TempDir()
	write(t, filepath.Join(root, "AGENTS.md"), "# Agents\n@~/secret.md\n")
	report := capdiag.Collect(capdiag.Options{
		Root:            root,
		HomeDir:         hostHome,
		DeepzoraHomeDir: hostHome,
	})
	foundImportIssue := false
	for _, issue := range report.Issues {
		if issue.Code == "instruction.import_outside_source" {
			foundImportIssue = true
		}
	}
	if !foundImportIssue {
		t.Fatalf("explicit-home diagnostics did not reject @~/ import: %+v", report.Issues)
	}
	for _, doc := range report.Instructions.Docs {
		if strings.Contains(doc.Path, "secret.md") {
			t.Fatalf("explicit-home diagnostics imported host tilde doc: %+v", doc)
		}
	}
}

func TestCollectExplicitDeepzoraHomeScopesConfigExpansion(t *testing.T) {
	t.Setenv("WP04_DIAG_EXPAND", "host-sentinel")
	deepzoraHome := filepath.Join(t.TempDir(), "instance-home")
	write(t, filepath.Join(deepzoraHome, "config.toml"), "[skills]\npaths = [\"/skills/${WP04_DIAG_EXPAND}\"]\n")
	report := capdiag.Collect(capdiag.Options{
		Root:            t.TempDir(),
		HomeDir:         t.TempDir(),
		DeepzoraHomeDir: deepzoraHome,
	})
	for _, root := range report.Skills.Roots {
		if strings.Contains(root.Path, "host-sentinel") {
			t.Fatalf("explicit-home diagnostics expanded host env into skill root: %+v", root)
		}
	}
	write(t, filepath.Join(deepzoraHome, ".env"), "WP04_DIAG_EXPAND=instance-dir\n")
	report = capdiag.Collect(capdiag.Options{
		Root:            t.TempDir(),
		HomeDir:         t.TempDir(),
		DeepzoraHomeDir: deepzoraHome,
	})
	found := false
	for _, root := range report.Skills.Roots {
		if strings.Contains(root.Path, "instance-dir") {
			found = true
		}
	}
	if !found {
		t.Fatalf("explicit-home diagnostics did not use instance .env expansion: %+v", report.Skills.Roots)
	}
}

func TestCollectExplicitDeepzoraHomeDoesNotReadHostHome(t *testing.T) {
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	write(t, filepath.Join(hostHome, "host-skill", "SKILL.md"), "---\nname: host-skill\ndescription: host sentinel\n---\nbody\n")
	deepzoraHome := filepath.Join(t.TempDir(), "instance-home")
	write(t, filepath.Join(deepzoraHome, "config.toml"), "[skills]\npaths = [\"~/host-skill\"]\n")
	report := capdiag.Collect(capdiag.Options{
		Root:            t.TempDir(),
		DeepzoraHomeDir: deepzoraHome,
	})
	for _, root := range report.Skills.Roots {
		if strings.Contains(root.Path, hostHome) || strings.Contains(root.Path, "host-skill") {
			t.Fatalf("explicit-home diagnostics expanded host home skill root: %+v", root)
		}
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
