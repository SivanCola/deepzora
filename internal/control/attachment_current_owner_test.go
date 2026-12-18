package control

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
)

func TestCurrentAttachmentStagingKeepsStoreWhenFirstSessionIsPublished(t *testing.T) {
	root := t.TempDir()
	service, err := session.NewService("local", session.NewFilesystemPersistence(filepath.Join(root, "current")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	oldDir := filepath.Join(root, "old-transcripts")
	executor := agent.New(nil, nil, agent.NewSession("system"), agent.Options{}, event.Discard)
	ctrl := newOwnedTestController(t, Options{Executor: executor, SessionDir: oldDir, SessionService: service, ExclusiveSession: true, Sink: event.Discard})
	staged := ctrl.sessionContentStore()
	if staged != ctrl.attachmentService().Store() {
		t.Fatal("a content lookup created an unowned draft lease store")
	}
	ref, err := staged.Put(t.Context(), bytes.NewBufferString("staged before first prompt"), sessioncontent.Metadata{MediaType: "text/plain"})
	if err != nil {
		t.Fatal(err)
	}
	owner, err := ctrl.EnsureSession(t.Context(), session.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	bound := ctrl.sessionContentStore()
	if staged.Root() != bound.Root() {
		t.Fatalf("content owner changed from %q to %q", staged.Root(), bound.Root())
	}
	got, err := bound.ReadRange(t.Context(), ref, 0, ref.Bytes)
	if err != nil || string(got) != "staged before first prompt" {
		t.Fatalf("staged content = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(oldDir, ".content-v1")); !os.IsNotExist(err) {
		t.Fatalf("legacy content root was used: %v", err)
	}
	ctrl.Close()
	<-ctrl.Closed()
	if err = service.Delete(t.Context(), owner); err != nil {
		t.Fatal(err)
	}
	if err := bound.Verify(t.Context(), ref); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("first published session did not own staged input", err)
	}
}
