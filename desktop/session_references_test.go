package service

import (
	"context"
	"errors"
	"testing"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

func TestSessionReferencesStayOnComposerTarget(t *testing.T) {
	app, root, refs := canonicalOrganizationFixture(t, "source", "allowed", "archived", "deleted", "desktop-team-private")
	ctx := t.Context()
	workspaceID, err := app.ensureDesktopWorkspace(ctx, "project", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.workspaceRegistry().ArchiveSession(ctx, "archived"); err != nil {
		t.Fatal(err)
	}
	if err := app.workspaceRegistry().SetLifecycle(ctx, []string{"deleted"}, workspacestate.Deleted); err != nil {
		t.Fatal(err)
	}
	if err := app.desktopSessionService("").SetTitle(ctx, refs["allowed"], "Changed title"); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	otherID, err := app.ensureDesktopWorkspace(ctx, "project", other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.desktopSessionService("").Create(ctx, session.CreateOptions{SessionID: "other", CWD: other, Origin: session.SessionOriginNew}); err != nil {
		t.Fatal(err)
	}
	if err := app.workspaceRegistry().AttachSession(ctx, "", otherID, "other", ""); err != nil {
		t.Fatal(err)
	}
	tab := &WorkspaceTab{ID: "origin", SessionID: "source", Scope: "project", WorkspaceRoot: root}
	tab.SessionWorkspace.ID = workspaceID
	app.tabs = map[string]*WorkspaceTab{"origin": tab, "other": {ID: "other", SessionID: "other", WorkspaceRoot: other}}
	app.activeTabID = "other"
	ref := refs["source"]
	target := ComposerTarget{Kind: "session", TabID: tab.ID, Session: &ref}
	list, err := app.ListSessionReferencesForTarget(target, "ticket")
	if err != nil || list.Incomplete || len(list.Sessions) != 1 || list.Sessions[0].Path != sessionRoute("allowed") || list.Sessions[0].Title != "Changed title" {
		t.Fatalf("wrong reference scope or metadata: %+v, %v", list, err)
	}
	if _, live := app.desktopSessions.referenceReads.Load("ticket"); live {
		t.Fatal("completed ticket retained")
	}
	ref = refs["allowed"]
	if _, err := app.ListSessionReferencesForTarget(target, "stale"); err == nil {
		t.Fatal("stale tab binding was accepted")
	}
	target.TabID = "closed"
	if _, err := app.ListSessionReferencesForTarget(target, "gone"); err == nil {
		t.Fatal("closed tab was retargeted")
	}
}

type referenceReader func(context.Context, session.SessionRef) (session.SessionInfo, error)

func (r referenceReader) Summary(ctx context.Context, ref session.SessionRef) (session.SessionInfo, error) {
	return r(ctx, ref)
}

func TestSessionReferenceReadCancellationAndPartialErrors(t *testing.T) {
	app, root, _ := canonicalOrganizationFixture(t, "source", "good", "corrupt", "missing", "desktop-team-hidden")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	app.desktopSessions.referenceReads.Store("active", cancel)
	defer app.desktopSessions.referenceReads.Delete("active")
	state, err := app.workspaceRegistry().LoadProjection(ctx)
	if err != nil {
		t.Fatal(err)
	}
	workspaceID, err := app.ensureDesktopWorkspace(ctx, "project", root)
	if err != nil {
		t.Fatal(err)
	}
	workspace := state.Workspaces[workspaceID]
	reads := 0
	reader := referenceReader(func(ctx context.Context, ref session.SessionRef) (session.SessionInfo, error) {
		reads++
		switch ref.SessionID {
		case "good":
			return session.SessionInfo{SessionID: "good", CWD: root, Preview: "Find me"}, nil
		case "corrupt":
			return session.SessionInfo{}, errors.New("unreadable metadata")
		case "missing":
			return session.SessionInfo{}, session.ErrSessionNotFound
		default:
			t.Fatalf("read ineligible session %s", ref.SessionID)
			return session.SessionInfo{}, nil
		}
	})
	app.CancelSessionReferenceRead("other")
	result, err := app.collectSessionReferences(ctx, reader, state, workspace, "source")
	if err != nil || !result.Incomplete || len(result.Sessions) != 1 || result.Sessions[0].Preview != "Find me" || reads != 3 {
		t.Fatalf("partial references: %+v, reads=%d err=%v", result, reads, err)
	}
	app.CancelSessionReferenceRead("active")
	_, err = app.collectSessionReferences(ctx, reader, state, workspace, "source")
	if !errors.Is(err, context.Canceled) || reads != 3 {
		t.Fatalf("canceled lookup continued: reads=%d err=%v", reads, err)
	}
}
