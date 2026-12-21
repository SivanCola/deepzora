package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/boot"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/session"
)

func canonicalWorkspaceOpenFixture(t *testing.T) (*App, *WorkspaceTab, *session.Runtime, string, string) {
	t.Helper()
	isolateDesktopUserDirs(t)
	model, _ := configureSwitchableDefaultModels(t)
	app := NewApp()
	t.Cleanup(app.closeSessionServices)
	app.ctx = context.Background()
	// Identical display names must not collapse distinct workspace identities.
	rootA, rootB := filepath.Join(t.TempDir(), "project"), filepath.Join(t.TempDir(), "project")
	for _, root := range []string{rootA, rootB} {
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	workspaceA, err := app.ensureDesktopWorkspace(t.Context(), "project", rootA)
	if err != nil {
		t.Fatal(err)
	}
	workspaceB, err := app.ensureDesktopWorkspace(t.Context(), "project", rootB)
	if err != nil {
		t.Fatal(err)
	}
	service := app.desktopSessionService("")
	create := func(id, cwd, workspace string) *session.Runtime {
		runtime, err := service.Create(t.Context(), session.CreateOptions{SessionID: id, CWD: cwd, Origin: session.SessionOriginNew})
		if err != nil {
			t.Fatal(err)
		}
		appendSessionTestModel(t, runtime, id+"-model", model)
		appendSessionTestMessage(t, runtime, id+"-system", provider.Message{ID: id + "-system", Role: provider.RoleSystem, Content: "test system"})
		appendSessionTestMessage(t, runtime, id+"-message", provider.Message{ID: id + "-user", Role: provider.RoleUser, Content: id})
		if err := app.workspaceRegistry().AttachSession(t.Context(), "", workspace, id, ""); err != nil {
			t.Fatal(err)
		}
		return runtime
	}
	source, target := create("session-A", rootA, workspaceA), create("session-B", rootB, workspaceB)
	sink := &tabEventSink{tabID: "source-tab", app: app}
	ctrl, err := app.buildTabControllerBoot(app.ctx, boot.Options{Model: model, WorkspaceRoot: rootA, SessionDir: desktopSessionDir(rootA), Sink: sink})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.(control.IdentityLifecycle).OpenSession(t.Context(), source.Ref()); err != nil {
		t.Fatal(err)
	}
	tab := &WorkspaceTab{ID: "source-tab", Scope: "project", WorkspaceRoot: rootA, SessionID: source.Ref().SessionID, Ready: true, Ctrl: ctrl, model: model, sink: sink, disabledMCP: map[string]ServerView{}}
	tab.SessionWorkspace.ID = workspaceA
	// OpenSession can already publish runtime events through the sink.
	app.mu.Lock()
	app.tabs[tab.ID], app.tabOrder, app.activeTabID = tab, []string{tab.ID}, tab.ID
	app.newSessionRuntimeLocked(tab, sessionRuntimeKey(tab.currentSessionIdentity()))
	app.mu.Unlock()
	t.Cleanup(func() {
		if live := app.controllerForTab(tab); live != nil {
			live.Close()
		}
		if tab.SharedHostKey != "" {
			app.releaseSharedHost(tab.SharedHostKey)
		}
	})
	return app, tab, target, rootB, workspaceB
}

func TestCanonicalOpenRefreshesSameWorkspaceIdentity(t *testing.T) {
	app, tab, _, _, _ := canonicalWorkspaceOpenFixture(t)
	want, ctrl := tab.SessionWorkspace.ID, tab.Ctrl
	tab.SessionWorkspace.ID = "stale-workspace"
	if _, err := app.OpenSession(session.SessionRef{HostID: localDesktopHostID, SessionID: tab.SessionID}); err != nil {
		t.Fatal(err)
	}
	if tab.SessionWorkspace.ID != want || tab.Ctrl != ctrl {
		t.Fatal("same-session navigation did not reconcile its workspace identity")
	}
}

// A session whose writer another process holds (for example a CLI turn)
// opens read-only: the click publishes its surface in lease_blocked instead of
// failing, and neither the external writer nor the source session is touched.
func TestCanonicalOpenOfExternallyHeldSessionIsLeaseBlocked(t *testing.T) {
	app, tab, target, _, _ := canonicalWorkspaceOpenFixture(t)
	installNoopRuntimeEvents(app)
	ctrl := tab.Ctrl
	if err := app.desktopSessionService("").Close(t.Context(), target.Ref()); err != nil {
		t.Fatal(err)
	}
	other, err := session.NewService(localDesktopHostID, session.NewFilesystemPersistence(app.desktopSessions.root))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Shutdown(context.Background()) })
	lease, err := other.Open(t.Context(), target.Ref())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Release(context.Background()) })
	if err := ctrl.Snapshot(); err != nil {
		t.Fatal(err)
	}

	if _, err := app.OpenSession(target.Ref()); err != nil {
		t.Fatalf("externally held session did not open read-only: %v", err)
	}
	var opened *WorkspaceTab
	waitFor(t, "lease_blocked surface", func() bool {
		app.mu.RLock()
		defer app.mu.RUnlock()
		opened = app.tabs[app.activeTabID]
		return opened != nil && opened != tab && opened.SessionID == target.Ref().SessionID &&
			app.sessionRuntimeViewLocked(opened).Phase == sessionRuntimeLeaseBlocked
	})
	app.mu.RLock()
	ready, count := opened.Ready, len(app.tabs)
	app.mu.RUnlock()
	if ready || count != 1 {
		t.Fatalf("lease-blocked surface: ready=%v tabs=%d", ready, count)
	}
	history, err := app.ReadSessionHistory(target.Ref(), "", 8)
	if err != nil || len(history.Messages) == 0 {
		t.Fatalf("history unreadable while blocked: %v", err)
	}
	// The external writer keeps appending after the blocked open.
	appendSessionTestMessage(t, lease.Runtime(), "external-after-open", provider.Message{ID: "external-after-open", Role: provider.RoleUser, Content: "still writing"})
}

func TestCanonicalOpenRejectsConflictingMembership(t *testing.T) {
	app, tab, target, _, workspaceB := canonicalWorkspaceOpenFixture(t)
	ctrl := tab.Ctrl
	state, err := app.workspaceRegistry().Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	owner := state.Workspaces[workspaceB]
	owner.Root = tab.WorkspaceRoot
	state.Workspaces[workspaceB] = owner
	body, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.workspaceRegistry().Path(), body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.OpenSession(target.Ref()); !errors.Is(err, errSessionWorkspaceConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if tab.Ctrl != ctrl || tab.SessionID != "session-A" {
		t.Fatal("conflict modified current runtime")
	}
	if got := friendlySessionLoadError(errSessionWorkspaceConflict); !errors.Is(got, errSessionWorkspaceConflict) {
		t.Fatalf("conflict disguised as corruption: %v", got)
	}
}

func TestCanonicalOpenRecoversFailedSurface(t *testing.T) {
	app, tab, target, rootB, _ := canonicalWorkspaceOpenFixture(t)
	tab.Ctrl.Close()
	app.mu.Lock()
	tab.Ctrl, tab.Ready, tab.StartupErr = nil, false, errSessionWorkspaceConflict.Error()
	app.mu.Unlock()
	if _, err := app.OpenSession(target.Ref()); err != nil {
		t.Fatal(err)
	}
	if !tab.Ready || tab.StartupErr != "" || !sameDesktopPath(tab.WorkspaceRoot, rootB) {
		t.Fatal("failed surface did not recover")
	}
}

func TestCanonicalOpenCommitsTargetWorkspace(t *testing.T) {
	app, tab, target, rootB, workspaceB := canonicalWorkspaceOpenFixture(t)
	if err := app.workspaceRegistry().EnsureSessionTopic(t.Context(), target.Ref().SessionID, "topic-B", "Target topic"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.OpenSession(target.Ref()); err != nil {
		t.Fatalf("open: %v", err)
	}
	if tab.SessionID != target.Ref().SessionID || !sameDesktopPath(tab.WorkspaceRoot, rootB) || tab.SessionWorkspace.ID != workspaceB {
		t.Fatalf("wrong destination binding; got session=%s root=%s workspace=%s", tab.SessionID, tab.WorkspaceRoot, tab.SessionWorkspace.ID)
	}
	if tab.TopicID != "topic-B" || tab.TopicTitle != "Target topic" {
		t.Fatalf("wrong destination topic; got id=%q title=%q", tab.TopicID, tab.TopicTitle)
	}

	persisted := loadTabsFile()
	if len(persisted.Tabs) != 1 || persisted.Tabs[0].SessionID != "session-B" || persisted.Tabs[0].TopicID != "topic-B" || !sameDesktopPath(persisted.Tabs[0].WorkspaceRoot, rootB) {
		t.Fatalf("destination binding not persisted: %+v", persisted)
	}
	err := app.validateDesktopWorkspaceMembership(t.Context(), workspaceB, target.Ref())
	if err != nil {
		t.Fatalf("restart validation: %v", err)
	}
	if root, ok := safeControllerWorkspaceRoot(tab.Ctrl); !ok || !sameDesktopPath(root, rootB) {
		t.Fatalf("controller workspace = %q, available=%v", root, ok)
	}
}

func TestCanonicalStartupRejectsInconsistentPersistedWorkspace(t *testing.T) {
	app, tab, target, _, _ := canonicalWorkspaceOpenFixture(t)
	tab.Ctrl.Close()
	tab.Ctrl, tab.Ready = nil, false
	previousRoot, previousWorkspace := tab.WorkspaceRoot, tab.SessionWorkspace.ID
	tab.SessionID = target.Ref().SessionID
	tab.TopicID, tab.TopicTitle = "old-topic", "old title"
	app.saveTabs()
	if app.prepareTabControllerWorkspace(tab, t.Context(), 0, app.ctx) {
		t.Fatal("inconsistent historical binding was accepted")
	}
	if tab.WorkspaceRoot != previousRoot || tab.SessionWorkspace.ID != previousWorkspace || tab.TopicID != "old-topic" {
		t.Fatalf("startup rewrote inconsistent binding: %+v", persistedDesktopTabEntry(tab))
	}
	if tab.Ctrl != nil || tab.StartupErr == "" {
		t.Fatal("startup must report the conflict without constructing a controller")
	}
}
