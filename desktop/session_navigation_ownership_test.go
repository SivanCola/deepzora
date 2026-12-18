package service

import (
	"context"
	"github.com/SivanCola/deepzora/internal/event"
	"testing"

	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/session"
)

func TestCanonicalNavigationSameWorkspaceBlankRetainsHost(t *testing.T) {
	app, tab, _, _, _ := canonicalWorkspaceOpenFixture(t)
	root, workspace := tab.WorkspaceRoot, tab.SessionWorkspace.ID
	app.acquireSharedHost(root)
	tab.SharedHostKey = root
	original := tab.Ctrl
	active := &activeNavigationController{SessionAPI: original, IdentityLifecycle: original.(control.IdentityLifecycle), status: event.RuntimeStateSnapshot{Running: true}}
	tab.Ctrl = active
	t.Cleanup(original.Close)
	target, err := app.desktopSessionService("").Create(t.Context(), session.CreateOptions{SessionID: "blank", CWD: root, Origin: session.SessionOriginNew})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.workspaceRegistry().AttachSession(t.Context(), "", workspace, target.Ref().SessionID, ""); err != nil {
		t.Fatal(err)
	}
	source := session.SessionRef{HostID: localDesktopHostID, SessionID: tab.SessionID}
	if _, err := app.OpenSession(target.Ref()); err != nil {
		t.Fatal(err)
	}
	if ref, _ := active.SessionRef(); ref != source || tab.Ctrl == active {
		t.Fatal("blank target rebound the active source")
	}
	if refs, ok := sharedHostRefsForTest(t, app, root); !ok || refs != 2 {
		t.Fatalf("both runtimes require a host reference, got %d", refs)
	}
	if _, err := app.OpenSession(source); err != nil {
		t.Fatal(err)
	}
	if refs, ok := sharedHostRefsForTest(t, app, root); !ok || refs != 1 {
		t.Fatalf("idle replacement leaked or released source host, refs=%d", refs)
	}
}

// Opening a session another process writes publishes a lease_blocked surface;
// the source that is still running a turn moves to the background intact.
func TestCanonicalOpenOfHeldSessionKeepsActiveSourceRunning(t *testing.T) {
	app, tab, target, _, _ := canonicalWorkspaceOpenFixture(t)
	installNoopRuntimeEvents(app)
	original := tab.Ctrl
	active := &activeNavigationController{SessionAPI: original, IdentityLifecycle: original.(control.IdentityLifecycle), status: event.RuntimeStateSnapshot{PendingPrompt: true}}
	tab.Ctrl = active
	before := tab.SessionID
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
	if _, err := app.OpenSession(target.Ref()); err != nil {
		t.Fatalf("held target rejected: %v", err)
	}
	app.mu.RLock()
	detached := false
	for _, background := range app.detachedSessions {
		detached = detached || background == tab
	}
	app.mu.RUnlock()
	if tab.Ctrl != active || tab.SessionID != before || active.closed || !detached {
		t.Fatal("running source was not kept intact in the background")
	}
}
