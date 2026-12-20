package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestCapabilityDiagnosticsStaticUsesWorkspaceRoot(t *testing.T) {
	isolateDesktopUserDirs(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# workspace agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := NewApp()
	app.mu.Lock()
	tab := &WorkspaceTab{
		ID:            "diag",
		Scope:         "project",
		WorkspaceRoot: root,
		Ready:         true,
		disabledMCP:   map[string]ServerView{},
	}
	app.tabs = map[string]*WorkspaceTab{"diag": tab}
	app.tabOrder = []string{"diag"}
	app.activeTabID = "diag"
	app.mu.Unlock()

	report := app.CapabilityDiagnostics(false)
	if report.Live {
		t.Fatal("static diagnostics must not set live")
	}
	if report.SchemaVersion != 1 {
		t.Fatalf("schema = %d", report.SchemaVersion)
	}
}

func TestCapabilityDiagnosticsRuntimeUsesActiveHost(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	host := plugin.NewHost()
	ctrl := control.New(control.Options{Host: host})
	app.setTestCtrl(ctrl, "test-model")

	report := app.CapabilityDiagnostics(true)
	if report.SchemaVersion != 1 {
		t.Fatalf("schema = %d", report.SchemaVersion)
	}
	_ = app.CapabilityDiagnostics(true)
	if ctrl.Host() != host {
		t.Fatal("diagnostics must reuse the same Host pointer")
	}
}

func TestCapabilityDiagnosticsAtomicSnapshot(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	host := plugin.NewHost()
	ctrl := control.New(control.Options{Host: host})
	root := t.TempDir()
	app.mu.Lock()
	app.tabs = map[string]*WorkspaceTab{
		"t1": {
			ID: "t1", Scope: "project", WorkspaceRoot: root, Ready: true,
			Ctrl: ctrl, disabledMCP: map[string]ServerView{},
		},
	}
	app.tabOrder = []string{"t1"}
	app.activeTabID = "t1"
	app.mu.Unlock()

	gotRoot, gotHost, gotAllowed := app.activeDiagSnapshot(true)
	if gotRoot != root {
		t.Fatalf("root = %q, want %q", gotRoot, root)
	}
	if gotHost != host {
		t.Fatal("host mismatch from atomic snapshot")
	}
	if gotAllowed == nil || !gotAllowed("srv") {
		t.Fatal("active controller server admission gate was not captured")
	}
}

func TestCapabilityDiagnosticsFiltersRuntimeFailuresByControllerAdmission(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	host := plugin.NewHost()
	rt := agent.NewMCPCapabilityRuntime(context.Background(), host, nil, nil, nil)
	rt.SetServerAdmission(func(string) bool { return false })
	ctrl := control.New(control.Options{Host: host, CapabilityRuntime: rt})
	root := t.TempDir()
	app.mu.Lock()
	app.tabs = map[string]*WorkspaceTab{
		"t1": {
			ID: "t1", Scope: "project", WorkspaceRoot: root, Ready: true,
			Ctrl: ctrl, disabledMCP: map[string]ServerView{},
		},
	}
	app.tabOrder = []string{"t1"}
	app.activeTabID = "t1"
	app.mu.Unlock()
	host.RecordFailure(plugin.Spec{Name: "denied"}, errors.New("boom"))

	report := app.CapabilityDiagnostics(true)
	for _, issue := range report.Issues {
		if issue.Name == "denied" {
			t.Fatalf("denied server leaked into diagnostics: %+v", issue)
		}
	}
}

func TestCapabilityDiagnosticsMasksInstanceSecretValues(t *testing.T) {
	isolateDesktopUserDirs(t)
	dir := filepath.Join(config.DeepzoraHomeDir(), "bot-channels")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	key := "bot-channels:" + dir
	value := secrets.Labeled{Label: "DESKTOP_DIAG", Value: "desktop-capdiag-private-value"}
	t.Cleanup(func() {
		secrets.UnwatchValues(key)
		secrets.ForgetValues([]secrets.Labeled{value})
	})
	secrets.WatchValuesChecked(key, func() ([]secrets.Labeled, error) { return []secrets.Labeled{value}, nil })

	app := NewApp()
	host := plugin.NewHost()
	ctrl := control.New(control.Options{Host: host})
	t.Cleanup(ctrl.Close)
	root := t.TempDir()
	app.mu.Lock()
	app.tabs = map[string]*WorkspaceTab{
		"t1": {
			ID: "t1", Scope: "project", WorkspaceRoot: root, Ready: true,
			Ctrl: ctrl, disabledMCP: map[string]ServerView{},
		},
	}
	app.tabOrder = []string{"t1"}
	app.activeTabID = "t1"
	app.mu.Unlock()
	host.RecordFailure(plugin.Spec{Name: "secret-server"}, fmt.Errorf("transport failed with %s", value.Value))

	report := app.CapabilityDiagnostics(true)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, value.Value) {
		t.Fatalf("desktop capability diagnostics leaked instance secret: %s", text)
	}
	if !strings.Contains(text, secrets.Mark(value.Label)) {
		t.Fatalf("desktop capability diagnostics missing instance mark %q: %s", secrets.Mark(value.Label), text)
	}
}

func TestCapabilityDiagnosticsRuntimeUnavailableWithoutTab(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	// Explicitly empty tabs.
	app.mu.Lock()
	app.tabs = map[string]*WorkspaceTab{}
	app.tabOrder = nil
	app.activeTabID = ""
	app.mu.Unlock()

	report := app.CapabilityDiagnostics(true)
	found := false
	for _, is := range report.Issues {
		if is.Code == "mcp.runtime_unavailable" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected mcp.runtime_unavailable, issues=%+v", report.Issues)
	}
}
