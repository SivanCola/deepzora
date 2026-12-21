package hook

import (
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestLoadPluginHooksHonorsRecordedAuthorization(t *testing.T) {
	home := t.TempDir()
	deepzoraHome := filepath.Join(home, ".deepzora")
	root := filepath.Join(deepzoraHome, "plugins", "superpowers")
	writeHookTestFile(t, filepath.Join(root, pluginpkg.CodexManifest), `{
  "name": "superpowers",
  "version": "6.1.0",
  "skills": "./skills/"
}`)
	writeHookTestFile(t, filepath.Join(root, "hooks", "session-start-codex"), "#!/usr/bin/env bash\necho ok\n")
	entry := pluginpkg.InstalledPlugin{
		Name: "superpowers", Root: "plugins/superpowers", Version: "6.1.0",
		ManifestKind: "codex", Enabled: true, AuthorizedTier: "basic",
	}
	if err := pluginpkg.Upsert(deepzoraHome, entry); err != nil {
		t.Fatal(err)
	}
	if got := Load(LoadOptions{HomeDir: home, ProjectRoot: "/workspace"}); len(got) != 0 {
		t.Fatalf("unauthorized plugin hooks loaded: %+v", got)
	}

	entry.AuthorizedTier = "full_trust"
	if err := pluginpkg.Upsert(deepzoraHome, entry); err != nil {
		t.Fatal(err)
	}
	got := Load(LoadOptions{HomeDir: home, ProjectRoot: "/workspace"})
	if len(got) != 1 || got[0].Scope != ScopePlugin || got[0].Event != SessionStart {
		t.Fatalf("authorized plugin hooks = %+v", got)
	}
}
