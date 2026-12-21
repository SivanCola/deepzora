package historycatalog

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
)

func TestPurgeRemovesDeletedSearchTermsFromOpenCatalog(t *testing.T) {
	for _, compact := range []bool{false, true} {
		name := "segments"
		if compact {
			name = "single"
		}
		t.Run(name, func(t *testing.T) {
			root := testRoot(t, Root{Path: t.TempDir(), Scope: "global"})
			path := filepath.Join(t.TempDir(), "index.sqlite")
			ctx := t.Context()
			catalog, err := Open(ctx, Options{Path: path})
			if err != nil {
				t.Fatal(err)
			}
			defer catalog.Close(context.Background())
			const marker = "uniquetokendeleted"
			target := filepath.Join(root.Path, "target")
			source := func(path, text string) {
				t.Helper()
				saveMessages(t, path, provider.Message{Role: provider.RoleUser, Content: "initial line"}, provider.Message{Role: provider.RoleAssistant, Content: text})
				if err := catalog.ReconcileRoot(ctx, root); err != nil {
					t.Fatal(err)
				}
			}
			source(target, marker)
			source(filepath.Join(root.Path, "sibling"), "siblingword")
			if compact {
				if _, err := catalog.db.Exec("INSERT INTO history_fts(history_fts) VALUES('optimize')"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := catalog.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
				t.Fatal(err)
			}
			check := func(file string, want bool) {
				t.Helper()
				body, err := os.ReadFile(file)
				if err != nil && !(os.IsNotExist(err) && !want) {
					t.Fatal(err)
				}
				if bytes.Contains(body, []byte(marker)) != want {
					t.Errorf("unexpected full-text token in %s, want present=%v", filepath.Base(file), want)
				}
			}
			check(path, true)
			if err := catalog.Purge(ctx, target); err != nil {
				t.Fatal(err)
			}
			check(path, false)
			check(path+"-wal", false)
			for word, want := range map[string]int{marker: 0, "siblingword": 1} {
				got, err := catalog.Search(ctx, SearchRequest{Query: word})
				if err != nil || len(got.Items) != want {
					t.Errorf("search %s: hits=%d err=%v", word, len(got.Items), err)
				}
			}
		})
	}
}

func TestPurgeDefersSuccessUntilIndexReadersReleaseWAL(t *testing.T) {
	ctx := t.Context()
	c, err := Open(ctx, Options{Path: filepath.Join(t.TempDir(), "index.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	root := testRoot(t, Root{Path: t.TempDir(), Scope: "global"})
	file := filepath.Join(root.Path, "owner")
	saveMessages(t, file, provider.Message{Role: provider.RoleUser, Content: "retrytoken"})
	if err := c.ReconcileRoot(ctx, root); err != nil {
		t.Fatal(err)
	}
	tx, err := c.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var path string
	if err := tx.QueryRow("SELECT path FROM history_sources LIMIT 1").Scan(&path); err != nil {
		t.Fatal(err)
	}
	if err := c.Purge(ctx, file); err == nil {
		t.Error("reported purge completion while a reader held the old index")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	rev := c.revision.Load()
	if err := c.Purge(ctx, file); err != nil {
		t.Fatal(err)
	}
	if got := c.revision.Load(); got != rev {
		t.Errorf("retry of empty purge changed index revision %d -> %d", rev, got)
	}
}

func TestPurgeOldIndexWithAlreadyExpiredSource(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "legacy-search.sqlite")
	c, err := Open(ctx, Options{Path: file})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	c.db.SetMaxOpenConns(1)
	root := testRoot(t, Root{Path: t.TempDir(), Scope: "global"})
	const word = "retiredtermwithoutsource"
	target := filepath.Join(root.Path, "old")
	saveMessages(t, target, provider.Message{Role: provider.RoleUser, Content: word})
	if err := c.ReconcileRoot(ctx, root); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"DROP TABLE IF EXISTS storage_maintenance", "PRAGMA secure_delete=OFF", "DELETE FROM history_fts WHERE rowid IN (SELECT id FROM history_documents)", "DELETE FROM history_sources", "PRAGMA wal_checkpoint(TRUNCATE)"} {
		if _, err = c.db.ExecContext(ctx, step); err != nil {
			t.Fatal(err)
		}
	}
	containsWord := func(path string) bool {
		body, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return bytes.Contains(body, []byte(word))
	}
	if !containsWord(file) {
		t.Fatal("test requires an obsolete posting")
	}
	if err = c.Purge(ctx, target); err != nil {
		t.Fatal(err)
	}
	if containsWord(file) || containsWord(file+"-wal") {
		t.Fatal("removed source retained an old posting or preview")
	}
}
