package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
	"github.com/SivanCola/deepzora/internal/session"
)

// Use the production writer and a single host store. Both projects have the
// same size so an accidental cross-project read cannot pass by count alone.
func benchmarkSessionCatalog(b *testing.B, count int) *App {
	b.Helper()
	home := b.TempDir()
	b.Setenv("DEEPZORA_STATE_HOME", filepath.Join(home, "state"))
	persistence := session.NewFilesystemPersistence(filepath.Join(home, "catalog"))
	state := workspacestate.State{
		Version: workspacestate.SchemaVersion, Generation: 1, Initialized: true,
		WorkspaceIDs: []string{"first", "second"}, Workspaces: map[string]workspacestate.Workspace{},
		SessionStates: map[string]workspacestate.SessionState{},
	}
	for _, name := range state.WorkspaceIDs {
		root := filepath.Join(home, name)
		if err := os.MkdirAll(root, 0700); err != nil {
			b.Fatal(err)
		}
		workspace := workspacestate.Workspace{ID: name, Root: root, Title: name, Visible: true}
		for i := range count {
			id := fmt.Sprintf("%s-%03d", name, i)
			s, err := persistence.Create(session.CreateOptions{SessionID: id, CWD: root})
			if err != nil {
				b.Fatal(err)
			}
			if err := s.Close(b.Context()); err != nil {
				b.Fatal(err)
			}
			workspace.SessionIDs = append(workspace.SessionIDs, id)
			state.SessionStates[id] = workspacestate.SessionState{Lifecycle: workspacestate.Active, Generation: 1}
		}
		state.Workspaces[name] = workspace
	}
	registry := filepath.Join(home, "registry.json")
	body, err := json.Marshal(state)
	if err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(registry, body, 0600); err != nil {
		b.Fatal(err)
	}
	tab := &WorkspaceTab{ID: "bench", WorkspaceRoot: state.Workspaces["first"].Root}
	app := &App{tabs: map[string]*WorkspaceTab{tab.ID: tab}, activeTabID: tab.ID}
	app.desktopSessions.root = persistence.Root
	app.desktopSessions.workspaceState = workspacestate.NewStore(registry)
	b.Cleanup(func() {
		if err := app.closeSessionServicesResult(); err != nil {
			b.Error(err)
		}
	})
	return app
}

func BenchmarkDesktopListSessionsScoped(b *testing.B) {
	const size = 120
	app := benchmarkSessionCatalog(b, size)
	b.Run("history", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			rows := app.ListSessions()
			if len(rows) != size {
				b.Fatalf("ListSessions len = %d, want %d", len(rows), size)
			}
			for _, row := range rows {
				if !strings.HasPrefix(row.SessionID, "first-") || row.Error != "" {
					b.Fatalf("invalid history row: %+v", row)
				}
			}
		}
	})
	b.Run("history-panel", func(b *testing.B) {
		req := HistorySessionPageRequest{Scope: "project", WorkspaceRoot: app.activeTab().WorkspaceRoot, Limit: 50}
		b.ReportAllocs()
		for b.Loop() {
			page := app.ListHistorySessions(req)
			if page.ReadError != nil || len(page.Items) != 50 || page.NextCursor == "" {
				b.Fatalf("history panel: rows=%d, error=%+v", len(page.Items), page.ReadError)
			}
			for _, row := range page.Items {
				if row.Error != "" || !strings.HasPrefix(row.SessionID, "first-") {
					b.Fatalf("invalid history result: %+v", row)
				}
			}
			app.ReleaseReadSnapshot(page.SnapshotID)
		}
	})
	b.Run("exact", func(b *testing.B) {
		ref := session.SessionRef{HostID: localDesktopHostID, SessionID: "first-119"}
		b.ReportAllocs()
		for b.Loop() {
			node, err := app.GetSessionSummary(ref)
			if err != nil || node.Session == nil || *node.Session != ref {
				b.Fatalf("exact session: %+v, %v", node, err)
			}
		}
	})
	for _, tc := range []struct {
		name, query string
		want        int
	}{
		{"first-page", "", 50},
		{"search", "first-119", 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				page, err := app.ListWorkspaceSessions("first", tc.query, "", 50, false)
				if err != nil || len(page.Sessions) != tc.want || (page.NextCursor != "") != (tc.want < size && tc.query == "") {
					b.Fatalf("got %d sessions, cursor %q, err %v", len(page.Sessions), page.NextCursor, err)
				}
				for _, row := range page.Sessions {
					if row.Health != "healthy" || !strings.HasPrefix(row.Ref.SessionID, "first-") || !strings.Contains(row.Ref.SessionID, tc.query) {
						b.Fatalf("invalid page row: %+v", row)
					}
				}
			}
		})
	}
}
