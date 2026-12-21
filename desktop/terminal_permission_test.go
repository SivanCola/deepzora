package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/plugin"
)

func TestInteractiveTerminalEntryHonorsControllerAdmission(t *testing.T) {
	app := NewApp()
	root := t.TempDir()
	host := plugin.NewHost()
	t.Cleanup(host.Close)
	allowed := true
	ctrl := control.New(control.Options{Host: host, ToolAdmission: func(string) bool { return allowed }})
	t.Cleanup(ctrl.Close)
	tab := &WorkspaceTab{ID: "perm", Scope: "project", WorkspaceRoot: root, Ctrl: ctrl}
	app.tabs["perm"] = tab
	app.tabOrder = []string{"perm"}
	app.activeTabID = "perm"
	app.terminals = newTerminalManager(app)
	// A terminal opened while allowed stops accepting input once the instance
	// revokes shell admission; new terminal creation is rejected as well.
	manager := app.terminals
	proc := newFakeTerminalProcess()
	manager.start = func(terminalStartSpec) (terminalProcess, error) { return proc, nil }
	allowed = true
	target, err := app.terminalTargetForTab("perm", true)
	if err != nil {
		t.Fatalf("terminalTargetForTab: %v", err)
	}
	view, err := manager.createWithEnv("perm", target.workspaceKey, root, terminalCommand{path: "/bin/bash", label: "bash"}, nil)
	if err != nil {
		t.Fatalf("createWithEnv: %v", err)
	}
	allowed = false
	if err := app.WriteTerminalForTab("perm", view.ID, "echo should-not-run\n"); !errors.Is(err, errTerminalShellDisabled) {
		t.Fatalf("WriteTerminalForTab error = %v, want errTerminalShellDisabled", err)
	}
	proc.mu.Lock()
	writes := string(proc.writes)
	proc.mu.Unlock()
	if writes != "" {
		t.Fatalf("revoked terminal accepted input: %q", writes)
	}
	wv, err := app.TerminalWorkspaceForTab("perm")
	if err != nil {
		t.Fatalf("TerminalWorkspaceForTab: %v", err)
	}
	if wv.Available || !strings.Contains(wv.Reason, "permission policy") {
		t.Fatalf("terminal view = %+v, want unavailable by permission policy", wv)
	}
	if _, err := app.CreateTerminalForTab("perm", ".", "bash"); !errors.Is(err, errTerminalShellDisabled) {
		t.Fatalf("CreateTerminalForTab error = %v, want errTerminalShellDisabled", err)
	}
}
