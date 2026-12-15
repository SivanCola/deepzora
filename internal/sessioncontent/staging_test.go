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

func TestStagingRetainRequiresVerifiedContent(t *testing.T) {
	root := t.TempDir()
	objects := New(root)
	ref, err := objects.Put(t.Context(), strings.NewReader("first"), Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	staged := NewStaging(root)
	defer staged.CloseStaging()
	lease := filepath.Join(root, stagingDir, ref.Digest)
	// Keep the size and reference unchanged so only checking the actual
	// content can detect the difference.
	if err := os.WriteFile(objects.objectPath(ref.Digest), []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := staged.Retain(t.Context(), ref); err == nil {
		t.Fatal("accepted an object whose content no longer matches the digest")
	}
	if _, err := os.Lstat(lease); !os.IsNotExist(err) {
		t.Fatalf("failed verification left a lease: %v", err)
	}
	if err := os.WriteFile(objects.objectPath(ref.Digest), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := staged.Retain(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(lease); err != nil {
		t.Fatalf("verified object did not acquire its lease: %v", err)
	}
}
