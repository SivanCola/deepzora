package session

import (
	"bytes"
	"context"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func addContentFixture(t *testing.T, p *FilesystemPersistence, id, body string) (string, sessioncontent.Ref) {
	t.Helper()
	s, err := p.Create(CreateOptions{SessionID: id})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"message": provider.Message{Role: provider.RoleUser, ID: "msg", Content: body}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.AppendBatch(t.Context(), "message", []Event{{Kind: "message/complete", Payload: raw}})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := s.ContentStore().Put(t.Context(), bytes.NewReader(raw), sessioncontent.Metadata{MediaType: "application/json"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(p.Root, id), ref
}

func checkContentPair(t *testing.T, root string, ref sessioncontent.Ref, exists bool) {
	t.Helper()
	for prefix, suffix := range map[string]string{"objects": "", "indexes": ".json"} {
		path := filepath.Join(root, ".content-v1", prefix, ref.Digest[:2], ref.Digest[2:4], ref.Digest+suffix)
		_, err := os.Lstat(path)
		if exists && err != nil || !exists && !os.IsNotExist(err) {
			t.Errorf("%s must exist=%t, err=%v", prefix, exists, err)
		}
	}
}

func TestDeleteRetiresBothContentObjectsAndIntegrityIndexes(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	body := strings.Repeat("q", 128<<10)
	_, ref := addContentFixture(t, p, "one", body)
	_, same := addContentFixture(t, p, "two", body)
	if ref.Digest != same.Digest {
		t.Fatal("fixture not shared")
	}
	unrelated, err := sessioncontent.New(filepath.Join(p.Root, ".content-v1")).Put(t.Context(), strings.NewReader("unattributed"), sessioncontent.Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Delete(t.Context(), "one"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, ref, true)
	if err = p.Delete(t.Context(), "two"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, ref, false)
	checkContentPair(t, p.Root, unrelated, true)
}

func TestPurgeDoesNotDiscardAnotherSessionsUncommittedAttachment(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	live, err := p.Create(CreateOptions{SessionID: "draft"})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close(context.Background())
	victim, err := p.Create(CreateOptions{SessionID: "old"})
	if err != nil {
		t.Fatal(err)
	}
	write := func(s *Session, data string) sessioncontent.Ref {
		t.Helper()
		ref, err := s.ContentStore().Put(t.Context(), strings.NewReader(data), sessioncontent.Metadata{MediaType: "image/png"})
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	unique := write(victim, "private original")
	shared := write(victim, "draft original")
	if write(live, "draft original").Digest != shared.Digest {
		t.Fatal("draft fixture not shared")
	}
	oldStore := victim.ContentStore()
	if err := victim.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := p.PurgeWithTombstone(t.Context(), "old", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, unique, false)
	checkContentPair(t, p.Root, shared, true)
	if _, err := oldStore.Put(t.Context(), strings.NewReader("late"), sessioncontent.Metadata{}); err == nil {
		t.Error("late publication from deleted owner succeeded")
	}
	if err := live.ContentStore().Verify(t.Context(), shared); err != nil {
		t.Fatal(err)
	}
	if err := live.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := p.PurgeWithTombstone(t.Context(), "draft", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, shared, false)
}
