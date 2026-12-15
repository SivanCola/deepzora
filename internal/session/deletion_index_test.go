package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeletionJoinsOutstandingIndexWriters(t *testing.T) {
	for _, kind := range []string{"history", "search"} {
		for _, mode := range []string{"delete", "purge"} {
			t.Run(mode+"-"+kind, func(t *testing.T) {
				p := NewFilesystemPersistence(t.TempDir())
				ctx := t.Context()
				s, err := NewService("local", p)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Shutdown(context.Background())
				r, err := s.Create(ctx, CreateOptions{SessionID: "index-owner"})
				if err != nil {
					t.Fatal(err)
				}
				ref := r.Ref()
				if err = s.Close(ctx, ref); err != nil {
					t.Fatal(err)
				}
				q := s.Query()
				q.authorizeContentForGeneration(ref.SessionID, "generation", "digest", 12, "index")
				lock := q.projectionLock(kind, ref.SessionID)
				lock.Lock()
				done := make(chan error, 1)
				go func() {
					if mode == "delete" {
						done <- s.Delete(ctx, ref)
					} else {
						done <- s.PurgeWithTombstone(ctx, ref, func() error { return nil }, nil)
					}
				}()
				// Simulate a builder that opened the old generation before unlinking.
				// Its final publish must complete before the cache is retired.
				deadline := time.Now().Add(5 * time.Second)
				for {
					if _, err = os.Lstat(filepath.Join(p.Root, ref.SessionID)); os.IsNotExist(err) {
						break
					}
					if time.Now().After(deadline) {
						lock.Unlock()
						t.Fatal("source not quarantined")
					}
					time.Sleep(time.Millisecond)
				}
				cache := filepath.Join(p.Root, ".query-cache", ref.SessionID)
				var early bool
				select {
				case err = <-done:
					early = true
				case <-time.After(30 * time.Millisecond):
				}
				writeErr := os.MkdirAll(cache, 0700)
				if writeErr == nil {
					writeErr = os.WriteFile(filepath.Join(cache, kind+".sqlite"), []byte("late private index"), 0600)
				}
				lock.Unlock()
				if !early {
					err = <-done
				}
				if err != nil || writeErr != nil {
					t.Fatal(err, writeErr)
				}
				if early {
					t.Error("reported success before in-flight builder exited")
				}
				if _, err = os.Stat(cache); !os.IsNotExist(err) {
					t.Error("late index survived deletion")
				}
				q.contentMu.Lock()
				if len(q.contentGrants) != 0 {
					t.Error("authorization for deleted content retained")
				}
				q.contentMu.Unlock()
			})
		}
	}
}

func TestDeleteRetriesOnlyItsOwnIncompleteCleanup(t *testing.T) {
	ctx := t.Context()
	p := NewFilesystemPersistence(t.TempDir())
	dir, ref := addContentFixture(t, p, "cli", strings.Repeat("only in this owner", 9000))
	other, _ := addContentFixture(t, p, "other", strings.Repeat("neighbor", 15000))
	src := filepath.Join(other, currentLogName)
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(src, []byte("bad survivor"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = p.Delete(ctx, "cli"); err == nil {
		t.Fatal("unverified retirement reported success")
	}
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("private files retained")
	}
	checkContentPair(t, p.Root, ref, true)
	if err = os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = NewFilesystemPersistence(p.Root).Delete(ctx, "cli"); err != nil {
		t.Fatalf("could not resume the direct deletion: %v", err)
	}
	checkContentPair(t, p.Root, ref, false)
	if err = p.Delete(ctx, "cli"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatal("a missing source without a receipt authorized deletion", err)
	}
	unknown := filepath.Join(p.Root, ".trash", "unknown")
	if err = os.MkdirAll(unknown, 0700); err != nil {
		t.Fatal(err)
	}
	if err = p.Delete(ctx, "unknown"); err == nil {
		t.Fatal("accepted unowned trash")
	}
	if _, err = os.Stat(unknown); err != nil {
		t.Fatal("unowned stage was removed")
	}
}
