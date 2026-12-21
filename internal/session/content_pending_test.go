package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/attachment"
	"github.com/SivanCola/deepzora/internal/identitylock"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
	"github.com/SivanCola/deepzora/internal/sessioninbox"
)

func TestPurgeRetainsPreparedAttachmentUntilLastSessionRetires(t *testing.T) {
	ctx := t.Context()
	p := NewFilesystemPersistence(t.TempDir())
	src, err := p.Create(CreateOptions{SessionID: "old"})
	if err != nil {
		t.Fatal(err)
	}
	image, err := src.ContentStore().Put(ctx, strings.NewReader("original"), sessioncontent.Metadata{MediaType: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if err = src.Close(ctx); err != nil {
		t.Fatal(err)
	}
	pending, err := p.Create(CreateOptions{SessionID: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	defer pending.Close(context.Background())
	input := attachment.ImageInput{Kind: attachment.KindAttachment, Attachment: &attachment.AttachmentRef{Version: attachment.RefVersion, Content: image, Width: 1, Height: 1}}
	msg := provider.Message{Role: provider.RoleUser, ID: "queued", Content: "see image", ImageInputs: []attachment.ImageInput{input}}
	raw, _ := json.Marshal(map[string]any{"message": msg})
	batch, err := pending.PrepareBatchContext(ctx, "accept", Batch{Events: []Event{{Kind: "message/complete", Payload: raw}}})
	if err != nil {
		t.Fatal(err)
	}
	defer batch.Release()
	if err = p.Delete(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if err = pending.ContentStore().Verify(ctx, image); err != nil {
		t.Fatal("prepared input lost its image", err)
	}
	if _, err = pending.CommitPrepared(batch); err != nil {
		t.Fatal(err)
	}
	if err = pending.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Delete(ctx, "pending"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, image, false)
}

func TestPurgeIgnoresDigestInUnrelatedDiagnostic(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	ctx := t.Context()
	unrelated, err := sessioncontent.New(filepath.Join(p.Root, ".content-v1")).Put(ctx, strings.NewReader("unrelated original"), sessioncontent.Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Create(CreateOptions{SessionID: "victim"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"type": "custom", "details": unrelated})
	if _, err = s.AppendBatch(ctx, "diagnostic", []Event{{Kind: "diagnostic", Payload: data}}); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Delete(ctx, "victim"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, unrelated, true)
}

// A slow reader of a surviving queue may delay its own snapshot, but must
// never stop another session from publishing a staged attachment.
func TestPurgeDoesNotBlockPublicationBehindAnotherInbox(t *testing.T) {
	ctx := t.Context()
	p := NewFilesystemPersistence(t.TempDir())
	_, ref := addContentFixture(t, p, "purged", strings.Repeat("large", 19000))
	live, err := p.Create(CreateOptions{SessionID: "live"})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close(context.Background())
	inbox := InboxDirectory(filepath.Join(p.Root, "live"))
	if err = os.MkdirAll(inbox, 0700); err != nil {
		t.Fatal(err)
	}
	unlock, err := sessioninbox.FreezeSnapshot(ctx, inbox)
	if err != nil {
		t.Fatal(err)
	}
	starting := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- p.purgeWithTombstone(ctx, "purged", func() error { return nil }, nil, func(phase string) {
			if phase == "after-recovery-removal" {
				close(starting)
			}
		})
	}()
	<-starting
	// Allow the retiring reader to reach the frozen inbox.
	select {
	case <-time.After(80 * time.Millisecond):
	case err := <-done:
		unlock()
		t.Fatalf("purge did not wait for a stable inbox: %v", err)
	}
	writerCtx, cancel := context.WithTimeout(ctx, time.Second)
	_, writeErr := live.ContentStore().Put(writerCtx, strings.NewReader("another publication"), sessioncontent.Metadata{})
	cancel()
	unlock()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if writeErr != nil {
		t.Fatal("independent publication blocked behind frozen inbox", writeErr)
	}
	checkContentPair(t, p.Root, ref, false)
}

func TestPurgeLockFencesColdForkPublication(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	_, ref := addContentFixture(t, p, "parent", strings.Repeat("cold body", 14000))
	parent, err := p.Open("parent", ReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close(context.Background())
	release, err := identitylock.Acquire(t.Context(), filepath.Join(p.Root, ".content-v1", ".ownership.lock"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	child := filepath.Join(p.Root, "child")
	_, forkErr := parent.Fork(ctx, child, "child", 1)
	cancel()
	release()
	if !errors.Is(forkErr, context.DeadlineExceeded) {
		t.Fatalf("fork published across exclusive reference check: %v", forkErr)
	}
	if _, err = os.Stat(child); !os.IsNotExist(err) {
		t.Fatal("cancelled fork became visible")
	}
	if _, err = parent.Fork(t.Context(), child, "child", 1); err != nil {
		t.Fatal(err)
	}
	if err = parent.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = p.Delete(t.Context(), "parent"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, ref, true)
	if err = p.Delete(t.Context(), "child"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, ref, false)
}

func TestPurgeRechecksSurvivingQueueAfterEarlierPurge(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	ctx := t.Context()
	_, _ = addContentFixture(t, p, "first", strings.Repeat("first", 20000))
	original, err := p.Create(CreateOptions{SessionID: "image"})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := original.ContentStore().Put(ctx, strings.NewReader("pending image"), sessioncontent.Metadata{MediaType: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if err = original.Close(ctx); err != nil {
		t.Fatal(err)
	}
	queued, err := p.Create(CreateOptions{SessionID: "queue"})
	if err != nil {
		t.Fatal(err)
	}
	if err = queued.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Delete(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	inbox, err := sessioninbox.OpenAt("session-id:queue", InboxDirectory(filepath.Join(p.Root, "queue")), sessioninbox.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	image := attachment.ImageInput{Kind: attachment.KindAttachment, Attachment: &attachment.AttachmentRef{Content: ref, Version: attachment.RefVersion, Width: 1, Height: 1}}
	_, err = inbox.Enqueue(sessioninbox.EnqueueRequest{Envelope: sessioninbox.PromptEnvelope{DisplayText: "later", SubmitText: "later", ImageInputs: []attachment.ImageInput{image}}})
	inbox.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Delete(ctx, "image"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, ref, true)
	if err = p.Delete(ctx, "queue"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, ref, false)
}

func TestPurgeCannotReviveObjectsFromStaleProjection(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	dir, _ := addContentFixture(t, p, "removed", "private")
	if err := p.Delete(t.Context(), "removed"); err != nil {
		t.Fatal(err)
	}
	if _, err := contentStoreForSessionDir(dir).Put(t.Context(), strings.NewReader("late from deleted projection"), sessioncontent.Metadata{}); err == nil {
		t.Fatal("late read constructed an unbound writer for a removed physical owner")
	}
}

func TestPurgeKeepsClaimsThroughUnverifiableSurvivorAndRetry(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	ctx := t.Context()
	victim, ref := addContentFixture(t, p, "victim", strings.Repeat("retire when safe", 8800))
	survivor, kept := addContentFixture(t, p, "remaining", strings.Repeat("keep readable", 10000))
	log := filepath.Join(survivor, currentLogName)
	original, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(log, []byte("incomplete survivor"), 0600); err != nil {
		t.Fatal(err)
	}
	purge := func() error { return p.PurgeWithTombstone(ctx, "victim", func() error { return nil }) }
	if err := purge(); err == nil {
		t.Fatalf("could not prove reference set but purge was acknowledged")
	}
	for _, path := range []string{victim, recoveryCacheDir(victim), filepath.Join(p.Root, ".query-cache", "victim")} {
		if _, err = os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("left private data %s: %v", path, err)
		}
	}
	checkContentPair(t, p.Root, ref, true)
	receipt := filepath.Join(p.Root, ".purging", "victim.receipt")
	if _, err = os.Stat(receipt); err != nil {
		t.Fatal("missing retry receipt", err)
	}
	if err = os.WriteFile(log, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err = purge(); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, ref, false)
	checkContentPair(t, p.Root, kept, true)
	if _, err = os.Stat(receipt); !os.IsNotExist(err) {
		t.Fatal("receipt survived completion")
	}
}
