package service

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

// Count detail requests at the persistence boundary, including requests that
// hit the filesystem metadata cache. List walks the host store internally.
type catalogReadProbe struct {
	*session.FilesystemPersistence
	mu    sync.Mutex
	stats []string
	lists int
}

func (p *catalogReadProbe) Stat(ctx context.Context, id string) (session.SessionInfo, error) {
	p.mu.Lock()
	p.stats = append(p.stats, id)
	p.mu.Unlock()
	return p.FilesystemPersistence.Stat(ctx, id)
}

func (p *catalogReadProbe) List(ctx context.Context, cursor string, limit int) (session.SessionPage, error) {
	p.mu.Lock()
	p.lists++
	p.mu.Unlock()
	return p.FilesystemPersistence.List(ctx, cursor, limit)
}

func (p *catalogReadProbe) checkAndReset(t *testing.T, allowed ...string) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lists != 0 {
		t.Errorf("scanned the entire host catalog with %d List calls", p.lists)
	}
	for i, id := range p.stats {
		if !slices.Contains(allowed, id) || slices.Contains(p.stats[:i], id) {
			t.Errorf("Stat called %d times for %v, want at most once per member of %v", len(p.stats), p.stats, allowed)
			break
		}
	}
	p.stats, p.lists = nil, 0
}

// Seed through the regular writer, then use a fresh service so the first
// page cannot benefit from runtime state or in-memory metadata from setup.
func catalogScopeFixture(t *testing.T, ids ...string) (*App, string, string, *catalogReadProbe) {
	t.Helper()
	app, root, _ := canonicalOrganizationFixture(t)
	var workspaceID string
	for _, id := range ids {
		ref, workspace := createCurrentRegistrySession(t, app, root, id, id == "preview")
		workspaceID = workspace
		if id == "first-title" || id == "second-title" {
			if err := app.desktopSessionService("").SetTitle(t.Context(), ref, "Current"); err != nil {
				t.Fatal(err)
			}
		}
	}
	createCurrentRegistrySession(t, app, t.TempDir(), "current-elsewhere", false)
	if err := app.desktopSessionService("").Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	probe := &catalogReadProbe{FilesystemPersistence: session.NewFilesystemPersistence(app.desktopSessions.root)}
	service, err := session.NewService(localDesktopHostID, probe)
	if err != nil {
		t.Fatal(err)
	}
	app.sessionServices = map[string]*session.Service{app.desktopSessions.root: service}
	return app, root, workspaceID, probe
}

func requireCatalogPage(t *testing.T, app *App, workspace, query, cursor string, limit int, archived bool, want ...string) WorkspaceSessionPage {
	t.Helper()
	page, err := app.ListWorkspaceSessions(workspace, query, cursor, limit, archived)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, row := range page.Sessions {
		got = append(got, row.Ref.SessionID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("query %q cursor %q returned %v, want %v", query, cursor, got, want)
	}
	return page
}

func TestCatalogScopePaginatesBeforeReadingSessionDetails(t *testing.T) {
	app, _, workspace, probe := catalogScopeFixture(t, "zulu", "archived", "deleted", "alpha", "bravo", "charlie")
	registry := app.workspaceRegistry()
	if err := registry.ArchiveSession(t.Context(), "archived"); err != nil {
		t.Fatal(err)
	}
	if err := registry.SetLifecycle(t.Context(), []string{"deleted"}, workspacestate.Deleted); err != nil {
		t.Fatal(err)
	}
	first := requireCatalogPage(t, app, workspace, " ", "", 2, false, "zulu", "alpha")
	probe.checkAndReset(t, "zulu", "alpha")
	if first.NextCursor == "" {
		t.Fatal("first page lost its continuation")
	}
	last := requireCatalogPage(t, app, workspace, "", first.NextCursor, 2, false, "bravo", "charlie")
	probe.checkAndReset(t, "bravo", "charlie")
	if last.NextCursor != "" {
		t.Fatal("last page has a phantom continuation")
	}
	all := requireCatalogPage(t, app, workspace, "", "", 5, true, "zulu", "archived", "alpha", "bravo", "charlie")
	if !all.Sessions[1].Archived {
		t.Fatal("archived row lost its status")
	}
	if err := registry.ArchiveSession(t.Context(), "alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ListWorkspaceSessions(workspace, "", first.NextCursor, 2, false); err == nil {
		t.Fatal("accepted a cursor from before the archive")
	}
}

func TestCatalogScopeWarmSearchKeepsAllSubstringMatches(t *testing.T) {
	ids := []string{"first-title", "irrelevant", "pre-current-post", "current", "preview", "second-title", "unique-id"}
	app, _, workspace, probe := catalogScopeFixture(t, ids...)
	// Populate summaries with a different query so query-result memoization
	// alone cannot satisfy the read budget.
	requireCatalogPage(t, app, workspace, "no-match", "", 10, false)
	probe.checkAndReset(t, ids...)
	requireCatalogPage(t, app, workspace, "unique-id", "", 1, false, "unique-id")
	probe.checkAndReset(t, "unique-id")
	first := requireCatalogPage(t, app, workspace, "  CuRrEnT ", "", 3, false, "first-title", "pre-current-post", "current")
	probe.checkAndReset(t, "first-title", "pre-current-post", "current")
	if first.NextCursor == "" {
		t.Fatal("matching preview and duplicate title were dropped")
	}
	last := requireCatalogPage(t, app, workspace, "current", first.NextCursor, 3, false, "preview", "second-title")
	probe.checkAndReset(t, "preview", "second-title")
	if last.NextCursor != "" {
		t.Fatal("unexpected continuation after the last search match")
	}
	ref := session.SessionRef{HostID: localDesktopHostID, SessionID: "irrelevant"}
	if err := app.desktopSessionService("").SetTitle(t.Context(), ref, "A current update"); err != nil {
		t.Fatal(err)
	}
	requireCatalogPage(t, app, workspace, "current", "", 10, false, "first-title", "irrelevant", "pre-current-post", "current", "preview", "second-title")
}

func TestCatalogScopeExactSummarySkipsOtherMatches(t *testing.T) {
	app, _, _, probe := catalogScopeFixture(t, "first-title", "pre-current-post", "current", "preview")
	ref := session.SessionRef{HostID: localDesktopHostID, SessionID: "current"}
	row, err := app.GetSessionSummary(ref)
	if err != nil || row.Session == nil || *row.Session != ref {
		t.Fatalf("exact lookup returned %+v, %v", row, err)
	}
	probe.checkAndReset(t, ref.SessionID)
	if err := app.workspaceRegistry().ArchiveSession(t.Context(), ref.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GetSessionSummary(ref); !errors.Is(err, session.ErrSessionNotFound) {
		t.Fatalf("archived lookup returned %v", err)
	}
	probe.checkAndReset(t)
}

func TestCatalogScopeProjectHistorySkipsHostScan(t *testing.T) {
	app, root, workspace, probe := catalogScopeFixture(t, "older", "desktop-team-hidden", "archived", "deleted", "recent")
	registry := app.workspaceRegistry()
	if err := registry.ArchiveSession(t.Context(), "archived"); err != nil {
		t.Fatal(err)
	}
	if err := registry.SetLifecycle(t.Context(), []string{"deleted"}, workspacestate.Deleted); err != nil {
		t.Fatal(err)
	}
	if err := registry.AttachSession(t.Context(), "", workspace, "missing", ""); err != nil {
		t.Fatal(err)
	}
	rows := app.listSessionsFromDir(desktopSessionDir(root), sessionRoute("older"))
	probe.checkAndReset(t, "older", "recent", "missing")
	if len(rows) != 3 || rows[0].LastActivityAt < rows[1].LastActivityAt {
		t.Fatalf("expected two active sessions newest first and one unavailable row, got %+v", rows)
	}
	if rows[0].SessionID == rows[1].SessionID {
		t.Fatalf("duplicate history rows: %+v", rows)
	}
	for _, row := range rows[:2] {
		if (row.SessionID != "older" && row.SessionID != "recent") || row.Current != (row.SessionID == "older") {
			t.Fatalf("unexpected history row or current marker: %+v", row)
		}
	}
	if rows[2].SessionID != "missing" || rows[2].Error != "session_content_unavailable" || rows[2].TurnsState != "corrupt" {
		t.Fatalf("missing session should remain visible as unavailable, got %+v", rows[2])
	}
	page := requireCatalogPage(t, app, workspace, "missing", "", 1, false, "missing")
	if row := page.Sessions[0]; row.Health != "migrating" || row.MetadataStatus != "indexing" {
		t.Fatalf("missing workspace session lost its indexing placeholder: %+v", row)
	}
}
