package history

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndexedSearcherRequiresPrivateCatalogWithoutPath(t *testing.T) {
	globalCache := t.TempDir()
	t.Setenv("DEEPZORA_CACHE_HOME", globalCache)
	searcher := NewIndexedSearcher(Options{RequirePrivateCatalog: true})
	if _, err := searcher.Search(context.Background(), SearchRequest{Query: "hello"}); err == nil || !strings.Contains(err.Error(), "private catalog path") {
		t.Fatalf("search error = %v, want private catalog path failure", err)
	}
	status := searcher.IndexStatus()
	if status.State != "unavailable" || !strings.Contains(status.LastError, "private catalog path") {
		t.Fatalf("index status = %+v, want unavailable", status)
	}
	if err := searcher.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(filepath.Join(globalCache, "history-search", "v1.sqlite")); !os.IsNotExist(err) {
		t.Fatalf("fail-closed searcher opened global history index: %v", err)
	}
}
