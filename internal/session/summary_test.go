package session

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSessionSummaryRevalidatesExternalChangesAndLiveState(t *testing.T) {
	root := t.TempDir()
	p := NewFilesystemPersistence(root)
	svc, err := NewService("local", p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Shutdown(context.Background()) })
	svc.MetadataOnlyListings()
	ctx := t.Context()
	rt, err := svc.Create(ctx, CreateOptions{SessionID: "item", CWD: t.TempDir(), Origin: SessionOriginNew})
	if err != nil {
		t.Fatal(err)
	}
	ref := rt.Ref()
	q := svc.Query()
	check := func(want string) {
		t.Helper()
		got, err := q.Summary(ctx, ref)
		if err != nil || got.Preview != want || got.Ref != ref || got.MetadataStatus != MetadataReady {
			t.Fatalf("summary = %+v, err = %v, want preview %q", got, err, want)
		}
	}
	check("")
	appendRecoveryTestMessage(t, rt.Session(), "one", "hello")
	check("hello")
	if err := svc.Close(ctx, ref); err != nil {
		t.Fatal(err)
	}
	check("hello")
	check("hello")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := q.Summary(cancelled, ref); !errors.Is(err, context.Canceled) {
		t.Fatalf("cached read did not honor cancellation: %v", err)
	}
	for _, bad := range []SessionRef{{HostID: "remote", SessionID: "item"}, {HostID: "local", SessionID: "../item"}} {
		if _, err := q.Summary(ctx, bad); err == nil {
			t.Fatalf("invalid ref %+v returned a summary", bad)
		}
	}
	// Rewrite in place with exactly the same length and mtime, as well as
	// replacing the file. A time-only cache would keep returning "hello".
	path := catalogMetadataPath(filepath.Join(root, ".query-cache", ref.SessionID))
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	previews := []string{"world", "again"}
	if runtime.GOOS == "windows" {
		// NTFS does not reliably advance ChangeTime for an in-place rewrite
		// with restored length and mtime; replacement is covered by "again".
		previews = []string{"again"}
	}
	for _, preview := range previews {
		if preview == "again" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(path, bytes.ReplaceAll(data, []byte("hello"), []byte(preview)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stat.ModTime(), stat.ModTime()); err != nil {
			t.Fatal(err)
		}
		check(preview)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got, err := q.Summary(ctx, ref); err != nil || got.MetadataStatus != MetadataPending || got.Preview != "" || q.CatalogState().Pending != 1 {
		t.Fatalf("removed cache stayed visible: %+v, %v", got, err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	check("hello")
	if err := os.WriteFile(filepath.Join(root, "item", sessionHeaderName), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Summary(ctx, ref); err == nil {
		t.Fatal("cached summary masked a damaged session header")
	}
	if err := os.RemoveAll(filepath.Join(root, "item")); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Summary(ctx, ref); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("removed session stayed in the summary index: %v", err)
	}
}
