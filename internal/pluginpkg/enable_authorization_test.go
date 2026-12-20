package pluginpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetEnabledRequiresAuthorizationCoverage(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "plugins", "guarded")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"apiVersion":"deepzora.com/plugin/v2","name":"guarded","version":"1.0.0","contributes":{"mcpServers":{"helper":{"command":"bin/helper"}}}}`
	if err := os.WriteFile(filepath.Join(root, NativeManifest), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	entry := InstalledPlugin{
		Name: "guarded", Root: "plugins/guarded", Version: "1.0.0",
		ManifestKind: "deepzora", Enabled: false, AuthorizedTier: "basic",
	}
	if err := Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled(home, "guarded", true); err == nil || !strings.Contains(err.Error(), "reinstall to approve") {
		t.Fatalf("SetEnabled with insufficient authorization = %v, want reinstall to approve", err)
	}
	st, err := LoadState(home)
	if err != nil || len(st.Plugins) != 1 || st.Plugins[0].Enabled {
		t.Fatalf("state after rejected enable = %+v, %v", st.Plugins, err)
	}

	entry.AuthorizedTier = "full_trust"
	if err := Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled(home, "guarded", true); err != nil {
		t.Fatalf("SetEnabled after approval: %v", err)
	}
	st, err = LoadState(home)
	if err != nil || !st.Plugins[0].Enabled {
		t.Fatalf("state after approved enable = %+v, %v", st.Plugins, err)
	}

	st.Plugins[0].AuthorizedTier = "basic"
	if err := SaveState(home, st); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled(home, "guarded", false); err != nil {
		t.Fatalf("disable must stay allowed when authorization is insufficient: %v", err)
	}

	// Legacy records written before authorization tiers existed have no
	// recorded tier; they stay loadable and enableable for compatibility.
	st, err = LoadState(home)
	if err != nil || len(st.Plugins) != 1 {
		t.Fatalf("state before legacy enable = %+v, %v", st.Plugins, err)
	}
	st.Plugins[0].AuthorizedTier = ""
	if err := SaveState(home, st); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled(home, "guarded", true); err != nil {
		t.Fatalf("SetEnabled for unrecorded legacy authorization: %v", err)
	}
	st, err = LoadState(home)
	if err != nil || !st.Plugins[0].Enabled {
		t.Fatalf("state after legacy enable = %+v, %v", st.Plugins, err)
	}
}

func TestSetEnabledRejectsUnreadablePluginManifest(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "plugins", "broken")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, NativeManifest), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Upsert(home, InstalledPlugin{Name: "broken", Root: "plugins/broken", Version: "1.0.0", Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if err := SetEnabled(home, "broken", true); err == nil || !strings.Contains(err.Error(), "cannot be enabled") {
		t.Fatalf("SetEnabled with corrupt manifest = %v, want cannot be enabled", err)
	}
	st, err := LoadState(home)
	if err != nil || len(st.Plugins) != 1 || st.Plugins[0].Enabled {
		t.Fatalf("state after rejected corrupt enable = %+v, %v", st.Plugins, err)
	}
}

func TestInstalledListTextFlagsReinstallRequired(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "plugins", "guarded")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"apiVersion":"deepzora.com/plugin/v2","name":"guarded","version":"1.0.0","contributes":{"mcpServers":{"helper":{"command":"bin/helper"}}}}`
	if err := os.WriteFile(filepath.Join(root, NativeManifest), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	entry := InstalledPlugin{
		Name: "guarded", Root: "plugins/guarded", Version: "1.0.0",
		ManifestKind: "deepzora", Enabled: true, AuthorizedTier: "basic",
	}
	if err := Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	list, err := InstalledListText(home)
	if err != nil || !strings.Contains(list, "guarded [enabled; reinstall required]") {
		t.Fatalf("unauthorized list = %q, %v", list, err)
	}
	entry.AuthorizedTier = "full_trust"
	if err := Upsert(home, entry); err != nil {
		t.Fatal(err)
	}
	list, err = InstalledListText(home)
	if err != nil || !strings.Contains(list, "guarded [enabled]") || strings.Contains(list, "reinstall required") {
		t.Fatalf("approved list = %q, %v", list, err)
	}
}
