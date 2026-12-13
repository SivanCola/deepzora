//go:build darwin || linux || windows

package session

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionSummaryReusesUnchangedBlankSession(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	writer, err := p.Create(CreateOptions{SessionID: "blank", CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	info, err := p.summary(t.Context(), "blank")
	if err != nil {
		t.Fatal(err)
	}
	first := p.metadataReads.get("blank")
	if first == nil || !first.revision.current(p.Root) {
		files, _ := os.ReadDir(info.Path)
		t.Fatalf("unchanged blank session never became reusable: %+v, files %v", info, files)
	}
	if _, err := p.summary(t.Context(), "blank"); err != nil || p.metadataReads.get("blank") != first {
		t.Fatalf("summary was needlessly rebuilt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(info.Path, currentLogName), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if first.revision.current(p.Root) {
		t.Fatal("an external log append did not invalidate the summary")
	}
}

func TestSessionSummaryGenerationTracksSameSizeIdentityReplacement(t *testing.T) {
	ctx := t.Context()
	p := NewFilesystemPersistence(t.TempDir())
	svc, err := NewService("local", p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Shutdown(context.Background()) })
	svc.MetadataOnlyListings()
	s, err := p.Create(CreateOptions{SessionID: "list-generation", CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	q := svc.Query()
	ref := SessionRef{HostID: "local", SessionID: "list-generation"}
	info, err := q.Summary(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	full, err := q.StorageGeneration(ctx, ref)
	if err != nil || full == "" {
		t.Fatalf("generation: %q, %v", full, err)
	}
	if got, err := q.SummaryGeneration(ctx, ref); err != nil || got != full {
		t.Fatalf("display generation %q, %v", got, err)
	}
	cached := p.metadataReads.get(ref.SessionID)
	if cached.generation != full {
		t.Fatal("no generation attached to the cached summary")
	}
	if _, err := q.SummaryGeneration(ctx, SessionRef{HostID: "other", SessionID: ref.SessionID}); err == nil {
		t.Fatal("a cached generation crossed host boundaries")
	}
	path := filepath.Join(info.Path, storageIdentityName)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := strings.Repeat("a", len(full))
	if replacement == full {
		replacement = strings.Repeat("b", len(full))
	}
	if err := os.WriteFile(path, bytes.Replace(body, []byte(full), []byte(replacement), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got, err := q.SummaryGeneration(ctx, ref); err != nil || got != replacement {
		t.Fatalf("stale summary generation after replacement: %q, %v", got, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := q.SummaryGeneration(ctx, ref); !os.IsNotExist(err) {
		t.Fatalf("removed identity remained readable: %v", err)
	}
}
