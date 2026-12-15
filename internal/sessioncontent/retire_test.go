package sessioncontent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRetireRejectsUnexpectedDataAndAllowsRetry(t *testing.T) {
	for _, kind := range []string{"marker", "index-parent", "other-owner", "reference-check"} {
		t.Run(kind, func(t *testing.T) {
			parent := t.TempDir()
			bound := NewShared(filepath.Join(parent, ".content-v1"), parent)
			ctx := t.Context()
			id := filepath.Base(parent)
			ref, err := bound.Put(ctx, strings.NewReader("private body"), Metadata{})
			if err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(bound.root, ownersDir, ownerKey(id), ref.Digest)
			reset := func() {}
			protect := func(map[string]struct{}) error { return nil }
			switch kind {
			case "marker":
				if err := os.WriteFile(marker, []byte("foreign data"), 0600); err != nil {
					t.Fatal(err)
				}
				reset = func() {
					if data, err := os.ReadFile(marker); err != nil || string(data) != "foreign data" {
						t.Fatalf("unexpected file changed: %v", err)
					}
					if err := os.Truncate(marker, 0); err != nil {
						t.Fatal(err)
					}
				}
			case "index-parent":
				path := filepath.Dir(bound.indexPath(ref.Digest))
				if err := os.Rename(path, path+".saved"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path+".saved", path); err != nil {
					t.Skip(err)
				}
				reset = func() {
					if _, err := os.Stat(bound.indexPath(ref.Digest)); err != nil {
						t.Fatalf("followed symlink: %v", err)
					}
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(path+".saved", path); err != nil {
						t.Fatal(err)
					}
				}
			case "other-owner":
				file := filepath.Join(bound.root, ownersDir, "invalid")
				if err := os.WriteFile(file, []byte("other"), 0600); err != nil {
					t.Fatal(err)
				}
				reset = func() {
					if err := os.Remove(file); err != nil {
						t.Fatal(err)
					}
				}
			case "reference-check":
				protect = func(map[string]struct{}) error { return os.ErrPermission }
			}
			if err := bound.Retire(ctx, id, protect); err == nil {
				t.Fatal("invalid evidence incorrectly acknowledged")
			}
			if _, err := os.Lstat(marker); err != nil {
				t.Fatal("missing retry evidence", err)
			}
			reset()
			if err := bound.Retire(ctx, id, func(map[string]struct{}) error { return nil }); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{marker, bound.indexPath(ref.Digest), bound.objectPath(ref.Digest)} {
				if _, err := os.Lstat(file); !os.IsNotExist(err) {
					t.Errorf("retry did not retire %s", filepath.Base(file))
				}
			}
		})
	}
}

func TestPublishRejectsRedirectedOwnerDirectory(t *testing.T) {
	root := t.TempDir()
	other := filepath.Join(root, "another")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("another", filepath.Join(root, ownersDir)); err != nil {
		t.Skip(err)
	}
	if _, err := NewShared(root, t.TempDir()).Put(t.Context(), strings.NewReader("never publish"), Metadata{}); err == nil {
		t.Error("redirected marker directory accepted")
	}
	entries, err := os.ReadDir(other)
	if err != nil || len(entries) != 0 {
		t.Fatalf("redirected directory written: %v", err)
	}
}

func TestRetireCannotExpandConfirmedCandidateSet(t *testing.T) {
	owner := t.TempDir()
	root := t.TempDir()
	store := NewShared(root, owner)
	ctx := t.Context()
	original, err := store.Put(ctx, strings.NewReader("owner"), Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := New(root).Put(ctx, strings.NewReader("other"), Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	err = store.Retire(ctx, filepath.Base(owner), func(candidates map[string]struct{}) error {
		candidates[foreign.Digest] = struct{}{}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Verify(ctx, foreign); err != nil {
		t.Error("callback was able to delete an unclaimed original", err)
	}
	if err := store.Verify(ctx, original); !errors.Is(err, os.ErrNotExist) {
		t.Error("owner original survived", err)
	}
}
