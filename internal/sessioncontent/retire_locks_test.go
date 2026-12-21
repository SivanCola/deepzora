package sessioncontent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/identitylock"
)

func TestRetireErasesOnlyUnusedPublicationLocks(t *testing.T) {
	for _, kind := range []string{"idle", "object-busy", "index-busy", "nonempty", "redirect"} {
		t.Run(kind, func(t *testing.T) {
			ctx := t.Context()
			owner := t.TempDir()
			store := NewShared(t.TempDir(), owner)
			ref, err := store.Put(ctx, strings.NewReader("shared content with publication locks"), Metadata{})
			if err != nil {
				t.Fatal(err)
			}
			object := store.objectPath(ref.Digest)
			index := store.indexPath(ref.Digest)
			// Object publication needs the fallback lock on filesystems
			// without hard links. Exercise both layouts on every platform.
			locks := []string{object + ".publish.lock", index + ".publish.lock"}
			for _, lock := range locks {
				if err := os.WriteFile(lock, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			purge := func() error {
				return store.Retire(ctx, filepath.Base(owner), func(map[string]struct{}) error { return nil })
			}
			if kind != "idle" {
				target := locks[1]
				if kind == "object-busy" {
					target = locks[0]
				}
				switch kind {
				case "object-busy", "index-busy":
					release, err := identitylock.Acquire(ctx, target)
					if err != nil {
						t.Fatal(err)
					}
					err = purge()
					release()
					if !errors.Is(err, identitylock.ErrHeld) {
						t.Fatalf("busy lock retired: %v", err)
					}
				case "nonempty":
					if err := os.WriteFile(target, []byte("foreign"), 0600); err != nil {
						t.Fatal(err)
					}
					if err := purge(); err == nil {
						t.Fatal("nonempty lock accepted")
					}
					if data, err := os.ReadFile(target); err != nil || string(data) != "foreign" {
						t.Fatalf("foreign data changed: %v", err)
					}
					if err := os.Truncate(target, 0); err != nil {
						t.Fatal(err)
					}
				case "redirect":
					if err := os.Remove(target); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(object, target); err != nil {
						t.Skip(err)
					}
					if err := purge(); err == nil {
						t.Fatal("redirected lock accepted")
					}
					if err := os.Remove(target); err != nil {
						t.Fatal(err)
					}
				}
				if err := store.Verify(ctx, ref); err != nil {
					t.Fatalf("started removing a busy or unsafe pair: %v", err)
				}
			}
			if err := purge(); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{object, index, locks[0], locks[1]} {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Errorf("digest residue %s: %v", filepath.Base(path), err)
				}
			}
		})
	}
}

func TestUnboundWriterWaitsForRetirement(t *testing.T) {
	store := New(t.TempDir())
	release, err := store.access(t.Context(), identitylock.ModeExclusive)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err = store.Put(ctx, strings.NewReader("standalone"), Metadata{})
	release()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("writer bypassed exclusive retirement: %v", err)
	}
	if _, err = store.Put(t.Context(), strings.NewReader("standalone"), Metadata{}); err != nil {
		t.Fatal(err)
	}
}
