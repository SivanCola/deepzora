package service

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/session"
)

func TestMemoryCommandsForMissingTabFailClosed(t *testing.T) {
	isolateDesktopUserDirs(t)
	enableDesktopTeamModuleForTest(t)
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
	enableDesktopTeamModuleForTest(t)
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
	enableDesktopTeamModuleForTest(t)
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
	enableDesktopTeamModuleForTest(t)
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
	enableDesktopTeamModuleForTest(t)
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

func TestSessionHistoryTargetCommandsRejectMissingSession(t *testing.T) {
	isolateDesktopUserDirs(t)
	enableDesktopTeamModuleForTest(t)
	app := NewApp()
	selector := SessionSelector{Ref: &session.SessionRef{HostID: "local", SessionID: "missing-session-id"}}
	if _, err := app.SearchSessionHistoryForTarget(selector, "query", "", 10); err == nil {
		t.Fatal("SearchSessionHistoryForTarget(missing) unexpectedly succeeded")
	}
	if _, err := app.SessionHistoryWindowForTarget(selector, session.HistoryWindowRequest{}); err == nil {
		t.Fatal("SessionHistoryWindowForTarget(missing) unexpectedly succeeded")
	}
	if _, err := app.SessionMessageFieldForTab("missing-tab", "message-1", 1, "content", 0, 16); err == nil {
		t.Fatal("SessionMessageFieldForTab(missing) unexpectedly succeeded")
	}
	if _, err := app.SessionMessageFieldForTarget(selector, "message-1", 1, "content", 0, 16); err == nil {
		t.Fatal("SessionMessageFieldForTarget(missing) unexpectedly succeeded")
	}
}

func TestAttachmentCommandsRejectMissingTabBeforeTouchingClipboard(t *testing.T) {
	isolateDesktopUserDirs(t)
	enableDesktopTeamModuleForTest(t)
	app := NewApp()
	if _, err := app.SaveClipboardImage(); err == nil {
		t.Fatal("SaveClipboardImage without a tab unexpectedly succeeded")
	}
	if _, err := app.SaveClipboardImageForTab("missing-tab"); err == nil {
		t.Fatal("SaveClipboardImageForTab(missing) unexpectedly succeeded")
	}
	if _, err := app.SavePastedFile("note.txt", "data:text/plain;base64,aGk="); err == nil {
		t.Fatal("SavePastedFile without a tab unexpectedly succeeded")
	}
	if _, err := app.SavePastedFileForTab("missing-tab", "note.txt", "data:text/plain;base64,aGk="); err == nil {
		t.Fatal("SavePastedFileForTab(missing) unexpectedly succeeded")
	}
	if err := app.ReleaseDraftImageForTab("missing-tab", "draft-1"); err == nil {
		t.Fatal("ReleaseDraftImageForTab(missing) unexpectedly succeeded")
	}
}

func TestNativePickerCommandsFailClosedWithoutShellHost(t *testing.T) {
	isolateDesktopUserDirs(t)
	enableDesktopTeamModuleForTest(t)
	app := NewApp()
	if path, err := app.PickExportFile("session.md", "text/markdown"); err != nil || path != "" {
		t.Fatalf("PickExportFile without host = %q, %v; want empty path", path, err)
	}
	if dataURL, err := app.PickThemeBackground(); err == nil || dataURL != "" {
		t.Fatalf("PickThemeBackground without host = %q, %v; want unavailable error", dataURL, err)
	}
}

func TestRecordUIPerfDropsUnknownAndEmptySignals(t *testing.T) {
	isolateDesktopUserDirs(t)
	enableDesktopTeamModuleForTest(t)
	oldVersion := version
	version = "v1.0.0"
	t.Cleanup(func() { version = oldVersion })
	app := NewApp()
	metricsDir := t.TempDir()
	app.metrics.Store(newMetricsAggregator(metricsDir))
	app.RecordUIPerf(map[string]string{
		"ui_frame_p95":   "16ms",
		"unknown_signal": "must-not-persist",
		"ui_dom_nodes":   "",
	})
	counters := readCounters(filepath.Join(metricsDir, metricsPendingFile))
	if buckets := counters["ui_frame_p95"]; len(buckets) != 1 || buckets["16ms"] != 1 {
		t.Fatalf("ui_frame_p95 counters = %v, want one 16ms count", buckets)
	}
	if _, ok := counters["unknown_signal"]; ok {
		t.Fatalf("unknown UI perf signal was persisted: %v", counters["unknown_signal"])
	}
	if _, ok := counters["ui_dom_nodes"]; ok {
		t.Fatalf("empty UI perf bucket was persisted: %v", counters["ui_dom_nodes"])
	}
}

func TestTeamGroupCommandsRejectUnknownGroupAndAgent(t *testing.T) {
	app, agentID := newMemoryTeamApp(t)
	if err := app.ContinueTeamGroup("missing-group"); err == nil {
		t.Fatal("ContinueTeamGroup(unknown) unexpectedly succeeded")
	}
	if err := app.StopTeamGroup("missing-group"); err == nil {
		t.Fatal("StopTeamGroup(unknown) unexpectedly succeeded")
	}
	if err := app.StopTeamSeat(agentID, "missing-group"); err == nil {
		t.Fatal("StopTeamSeat(unknown group) unexpectedly succeeded")
	}
	if err := app.StopTeamSeat("missing-agent", ""); err == nil {
		t.Fatal("StopTeamSeat(unknown agent) unexpectedly succeeded")
	}
}

func TestTeamUsageTeamMessageAndProviderKeyCommandsRejectInvalidInput(t *testing.T) {
	isolateDesktopUserDirs(t)
	enableDesktopTeamModuleForTest(t)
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
	enableDesktopTeamModuleForTest(t)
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
