package history

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIndexedSearcherUsesExplicitCatalogPath(t *testing.T) {
	globalCache := t.TempDir()
	t.Setenv("DEEPZORA_CACHE_HOME", globalCache)
	path := filepath.Join(t.TempDir(), "history-search", "v1.sqlite")
	searcher := NewIndexedSearcher(Options{CatalogPath: path})
	t.Cleanup(func() { _ = searcher.Close(context.Background()) })
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("private history catalog %s was not created", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(globalCache, "history-search", "v1.sqlite")); !os.IsNotExist(err) {
		t.Fatalf("explicit catalog path also opened global history index: %v", err)
	}
}
