package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/mcplaunch"
	"github.com/SivanCola/deepzora/internal/plugin"
)

func newExcludedDesktopMCPApp(t *testing.T) (*App, *control.Controller, string, config.PluginEntry) {
	t.Helper()
	isolateDesktopUserDirs(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "deepzora.toml"), []byte(`
[[plugins]]
name = "excluded"
type = "http"
url = "https://mcp.example.test/mcp"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	approveWorkspace(t, dir)
	entry, found, err := desktopEffectiveMCPServer(dir, "excluded")
	if err != nil || !found {
		t.Fatalf("desktopEffectiveMCPServer = (%+v, %v, %v), want found", entry, found, err)
	}

	host := plugin.NewHost()
	runtime := agent.NewMCPCapabilityRuntime(context.Background(), host, nil, nil, nil)
	runtime.SetServerAdmission(func(string) bool { return false })
	ctrl := control.New(control.Options{Host: host, CapabilityRuntime: runtime, WorkspaceRoot: dir})
	t.Cleanup(func() {
		ctrl.Close()
		host.Close()
	})
	app := NewApp()
	app.tabs = map[string]*WorkspaceTab{
		"active": {
			ID: "active", Scope: "global", WorkspaceRoot: dir, Ready: true,
			Ctrl: ctrl, disabledMCP: map[string]ServerView{},
		},
	}
	app.activeTabID = "active"
	return app, ctrl, dir, entry
}

func assertNoMCPActivationOverride(t *testing.T, entry config.PluginEntry, dir string) {
	t.Helper()
	store := config.DefaultMCPActivationStore()
	scope, workspace, source, owner := config.ActivationIdentity(entry, dir)
	if _, found, err := store.Lookup(scope, workspace, source, owner, entry.Name); err != nil {
		t.Fatalf("lookup activation override: %v", err)
	} else if found {
		t.Fatalf("excluded MCP server %q gained a durable activation override", entry.Name)
	}
}

func TestReconnectMCPServerRejectsExcludedBeforeExplicitStart(t *testing.T) {
	app, _, dir, entry := newExcludedDesktopMCPApp(t)
	assertNoMCPActivationOverride(t, entry, dir)

	err := app.ReconnectMCPServer(entry.Name)
	if err == nil || !strings.Contains(err.Error(), "excluded by the active session preset or instance tool ceiling") {
		t.Fatalf("ReconnectMCPServer error = %v, want admission refusal", err)
	}
	assertNoMCPActivationOverride(t, entry, dir)
}

func TestSetMCPServerEnabledRejectsExcludedBeforeActivationWrite(t *testing.T) {
	app, _, dir, entry := newExcludedDesktopMCPApp(t)
	generation := app.currentExtensionGeneration()

	err := app.SetMCPServerEnabled(entry.Name, true)
	if err == nil || !strings.Contains(err.Error(), "excluded by the active session preset or instance tool ceiling") {
		t.Fatalf("SetMCPServerEnabled error = %v, want admission refusal", err)
	}
	// lockMCPMutation performs one final generation bump even when the gate
	// returns early; the excluded path must not add its own earlier bump.
	if got := app.currentExtensionGeneration(); got != generation+1 {
		t.Fatalf("SetMCPServerEnabled extension generation = %d, want single lock bump %d", got, generation+1)
	}
	assertNoMCPActivationOverride(t, entry, dir)
}

func TestUpdateMCPServerRejectsExcludedBeforeLaunchAuthorization(t *testing.T) {
	app, _, dir, entry := newExcludedDesktopMCPApp(t)
	before, err := os.ReadFile(filepath.Join(dir, "deepzora.toml"))
	if err != nil {
		t.Fatal(err)
	}

	err = app.UpdateMCPServer(entry.Name, MCPServerInput{
		Name: entry.Name, Transport: "http", URL: "https://changed.example.test/mcp",
	})
	if err == nil || !strings.Contains(err.Error(), "excluded by the active session preset or instance tool ceiling") {
		t.Fatalf("UpdateMCPServer error = %v, want admission refusal", err)
	}
	after, readErr := os.ReadFile(filepath.Join(dir, "deepzora.toml"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(after) != string(before) {
		t.Fatalf("UpdateMCPServer changed project config for an excluded server:\n%s", after)
	}
	if _, statErr := os.Stat(mcplaunch.ForWorkspace(config.DeepzoraHomeDir(), dir).Path()); !os.IsNotExist(statErr) {
		t.Fatalf("UpdateMCPServer wrote project launch authorization for an excluded server: %v", statErr)
	}
}
