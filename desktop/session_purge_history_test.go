package service

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/history"
	"github.com/SivanCola/deepzora/internal/historycatalog"
)

func TestPurgeRetiresSearchSourcesIncludingChildrenImmediately(t *testing.T) {
	a, ref := lifecycleFixture(t)
	seedCurrentHistoryChild(t, a, "sa_history-child", ref.SessionID, "childpurgeword")
	other := addLifecycleFixtureSession(t, a, "sibling")
	seedCurrentHistoryChild(t, a, "sa_kept", other.SessionID, "keptchildword")
	if err := a.ArchiveCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	readyCurrentDesktopHistory(t, a)
	catalog := history.SharedCatalog()
	check := func(q string, want int) {
		t.Helper()
		got, err := catalog.Search(t.Context(), historycatalog.SearchRequest{Query: q})
		if err != nil || len(got.Items) != want {
			t.Errorf("search %s: expected %d, got %d, err=%v", q, want, len(got.Items), err)
		}
	}
	check("history", 1)
	check("childpurgeword", 1)
	check("keptchildword", 1)
	if err := a.PurgeCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	check("history", 0)
	check("sibling", 1)
	check("childpurgeword", 0)
	check("keptchildword", 1)
}

// Simulate an earlier completed purge with no private cache. Neither the UI
// receipts nor the unopened search catalog can be discovered by a cache walk.
func TestCommittedPurgeRetiresStaleReceiptsAndColdSearch(t *testing.T) {
	a, ref := lifecycleFixture(t)
	ctx := t.Context()
	if err := a.ArchiveCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	readyCurrentDesktopHistory(t, a)
	if err := history.CloseSharedCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	s := a.workspaceRegistry()
	st, err := s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.BeginPurge(ctx, ref.SessionID, st.Generation); err != nil {
		t.Fatal(err)
	}
	if err = a.desktopSessionService("").Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if err = s.AdvancePurge(ctx, ref.SessionID, "content_removed"); err != nil {
		t.Fatal(err)
	}
	if err = s.CompletePurge(ctx, ref.SessionID); err != nil {
		t.Fatal(err)
	}
	ui := a.sessionUIStore()
	key := composerRecordKey(ref)
	for _, k := range []string{key, key + "-unknown"} {
		if _, err = ui.Save(ctx, "submission", k+"/receipt", "0", []byte(`"old receipt body"`)); err != nil {
			t.Fatal(err)
		}
	}
	if err = a.recoverDesktopSessionOperations(ctx); err != nil {
		t.Fatal(err)
	}
	for k, rev := range map[string]string{key: "0", key + "-unknown": "1"} {
		row, err := ui.Get(ctx, "submission", k+"/receipt")
		if err != nil || row.Revision != rev {
			t.Errorf("receipt %s revision=%s err=%v", k, row.Revision, err)
		}
	}
	if err = history.CloseSharedCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	catalog, err := historycatalog.Open(ctx, historycatalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close(context.Background())
	got, err := catalog.Search(ctx, historycatalog.SearchRequest{Query: "history"})
	if err != nil || len(got.Items) != 0 {
		t.Errorf("stale index hits=%d err=%v", len(got.Items), err)
	}
}
