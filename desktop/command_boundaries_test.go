package service

import (
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestMemoryCommandsForMissingTabFailClosed(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	if view := app.MemoryForTab("missing-tab"); view.Available || len(view.Facts) != 0 || len(view.Docs) != 0 {
		t.Fatalf("MemoryForTab(missing) = %+v, want empty view", view)
	}
	if path, err := app.RememberForTab("missing-tab", "project", "note"); err != nil || path != "" {
		t.Fatalf("RememberForTab(missing) = %q, %v; want no-op", path, err)
	}
	if err := app.ForgetForTab("missing-tab", "fact"); err != nil {
		t.Fatalf("ForgetForTab(missing) = %v, want no-op", err)
	}
	if err := app.Forget("fact"); err != nil {
		t.Fatalf("Forget without controller = %v, want no-op", err)
	}
	if restored, err := app.RestoreArchivedMemoryForTab("missing-tab", "archive"); err != nil || restored.Name != "" {
		t.Fatalf("RestoreArchivedMemoryForTab(missing) = %+v, %v; want no-op", restored, err)
	}
	if path, err := app.SaveDocForTab("missing-tab", "doc", "body"); err != nil || path != "" {
		t.Fatalf("SaveDocForTab(missing) = %q, %v; want no-op", path, err)
	}
	if path, err := app.SaveDoc("doc", "body"); err != nil || path != "" {
		t.Fatalf("SaveDoc without controller = %q, %v; want no-op", path, err)
	}
}

func TestGoalAndHistoryCommandsForMissingTarget(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	if app.ResumeGoalForTab("missing-tab") {
		t.Fatal("ResumeGoalForTab(missing) unexpectedly resumed a goal")
	}
	if app.PauseGoalForTab("missing-tab") {
		t.Fatal("PauseGoalForTab(missing) unexpectedly paused a goal")
	}
	if sessions := app.ListSessionsForTab("missing-tab"); len(sessions) != 0 {
		t.Fatalf("ListSessionsForTab(missing) = %v, want empty", sessions)
	}
	if status := app.GetHistoryIndexStatus(); strings.TrimSpace(status.State) == "" || strings.TrimSpace(string(status.Mode)) == "" {
		t.Fatalf("GetHistoryIndexStatus() = %+v, want non-empty state and mode", status)
	}
}

func TestTaskCatalogCommandsRejectUnknownTargets(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	if status := app.GetTaskCatalogStatus(); strings.TrimSpace(status.State) == "" || strings.TrimSpace(string(status.Mode)) == "" {
		t.Fatalf("GetTaskCatalogStatus() = %+v, want non-empty state and mode", status)
	}
	if _, err := app.CancelTaskByKey(TaskActionRequest{ProjectKey: "unknown-project-key", TaskID: "task-1"}); err == nil {
		t.Fatal("CancelTaskByKey(unknown project) unexpectedly succeeded")
	}
	if err := app.RebuildTaskCatalog(); err != nil {
		t.Fatalf("RebuildTaskCatalog: %v", err)
	}
}

func TestToolRecoveryPromptAndTabCommandsRejectMissingTab(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	if _, err := app.GetToolRecoveryForTab("missing-tab"); err == nil {
		t.Fatal("GetToolRecoveryForTab(missing) unexpectedly succeeded")
	}
	if _, err := app.RevokePermissionGrantForTab("missing-tab", "tool", "write_file", 1); err == nil {
		t.Fatal("RevokePermissionGrantForTab(missing) unexpectedly succeeded")
	}
	if err := app.Steer("guidance"); err == nil {
		t.Fatal("Steer without an active controller unexpectedly succeeded")
	}
	if view := app.MCPCapabilityMatrix(); len(view.Views) != 0 || view.HostProfile != "" {
		t.Fatalf("MCPCapabilityMatrix without active tab = %+v, want empty", view)
	}
	if _, err := app.MCPAppResourceDigest("missing-token"); err == nil {
		t.Fatal("MCPAppResourceDigest(missing) unexpectedly succeeded")
	}
}

func TestPresentedFileAndRevertCommandsRejectMissingTab(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	if err := app.OpenPresentedPathForTab("missing-tab", "call-1", "file.txt"); err == nil {
		t.Fatal("OpenPresentedPathForTab(missing) unexpectedly succeeded")
	}
	if _, err := app.ResolvePresentedPathForTab("missing-tab", "call-1", "file.txt"); err == nil {
		t.Fatal("ResolvePresentedPathForTab(missing) unexpectedly succeeded")
	}
	if err := app.RevealPresentedPathForTab("missing-tab", "call-1", "file.txt"); err == nil {
		t.Fatal("RevealPresentedPathForTab(missing) unexpectedly succeeded")
	}
	if _, err := app.SavePresentedPathAsForTab("missing-tab", "call-1", "file.txt"); err == nil {
		t.Fatal("SavePresentedPathAsForTab(missing) unexpectedly succeeded")
	}
	if view := app.PreviewWorkspaceFileRevertForTab("missing-tab", "a.go"); view.OK || view.Error == "" {
		t.Fatalf("PreviewWorkspaceFileRevertForTab(missing) = %+v, want error", view)
	}
	if view := app.CommitWorkspaceFileRevertForTab("missing-tab", "plan-1", "keep_current"); view.OK || view.Error == "" {
		t.Fatalf("CommitWorkspaceFileRevertForTab(missing) = %+v, want error", view)
	}
}

func TestTeamUsageTeamMessageAndProviderKeyCommandsRejectInvalidInput(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	if _, err := app.GetTeamUsage(TeamUsageRequest{From: "not-a-date", To: "2026-01-01"}); err == nil {
		t.Fatal("GetTeamUsage accepted an invalid date")
	}
	if _, err := app.GetTeamUsage(TeamUsageRequest{From: "2026-01-02", To: "2026-01-01"}); err == nil {
		t.Fatal("GetTeamUsage accepted a reversed range")
	}
	rows, err := app.GetTeamUsage(TeamUsageRequest{From: "2026-01-01", To: "2026-01-02"})
	if err != nil || len(rows) != 0 {
		t.Fatalf("GetTeamUsage(valid empty range) = %v, %v", rows, err)
	}
	result, err := app.SendTeamGroupMessage(TeamGroupPostRequest{RequestID: "short", GroupID: "g", Text: "hi"})
	if err != nil || result.Outcome != "rejected" || result.Reason != "invalid" {
		t.Fatalf("SendTeamGroupMessage(invalid request id) = %+v, %v", result, err)
	}
	if err := app.ClearProviderKey("DEEPZORA_UNKNOWN_PROVIDER_KEY"); err == nil {
		t.Fatal("ClearProviderKey(unknown key) unexpectedly succeeded")
	}
	if err := app.ClearProviderKey(""); err == nil {
		t.Fatal("ClearProviderKey(empty key) unexpectedly succeeded")
	}
}

func TestCredentialDiagnosticsCommandsUseSharedReport(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	report, err := app.CredentialDiagnostics(false)
	if err != nil || report.Home != config.DeepzoraHomeDir() || report.CredentialPath != config.UserCredentialsPath() {
		t.Fatalf("CredentialDiagnostics = %+v, %v", report, err)
	}
	foundLocation := false
	for _, check := range report.Checks {
		if check.ID == "location" && check.Status == "passed" {
			foundLocation = true
		}
	}
	if !foundLocation {
		t.Fatalf("CredentialDiagnostics checks = %+v, want passed location check", report.Checks)
	}
	repaired, err := app.RepairCredentials(true)
	if err != nil || repaired.Home != config.DeepzoraHomeDir() {
		t.Fatalf("RepairCredentials(dryRun) = %+v, %v", repaired, err)
	}
}
