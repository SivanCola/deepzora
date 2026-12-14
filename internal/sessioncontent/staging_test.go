package sessioncontent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStagingLeaseRequiresCanonicalDigestBeforeFileAccess(t *testing.T) {
	valid := strings.Repeat("a", 64)
	for _, name := range []string{"", "short", strings.ToUpper(valid), "nested/" + valid, valid[:63] + "."} {
		root := t.TempDir()
		store := NewStaging(root)
		if err := store.staging.acquire(t.Context(), root, name); err == nil {
			t.Errorf("accepted invalid lease name %q", name)
		}
		store.CloseStaging()
		if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
			t.Errorf("invalid lease %q touched storage: %v, %v", name, entries, err)
		}
	}

	store := NewStaging(t.TempDir())
	defer store.CloseStaging()
	if err := store.staging.acquire(t.Context(), store.root, valid); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(store.root, stagingDir, valid))
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
		t.Fatalf("valid lease missing or invalid: %v, %v", info, err)
	}
}

func TestStagingLeaseRejectsOccupiedFile(t *testing.T) {
	store := NewStaging(t.TempDir())
	defer store.CloseStaging()
	dir := filepath.Join(store.root, stagingDir)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("b", 64)
	name := filepath.Join(dir, digest)
	if err := os.WriteFile(name, []byte("other data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.staging.acquire(t.Context(), store.root, digest); err == nil {
		t.Fatal("accepted a nonempty file as a lease")
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != "other data" {
		t.Fatalf("unexpected file changed: %v", err)
	}
}
