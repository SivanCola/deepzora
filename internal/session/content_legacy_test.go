package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/attachment"
	"github.com/SivanCola/deepzora/internal/sessioncontent"
	"github.com/SivanCola/deepzora/internal/sessioninbox"
)

func withoutContentMarkers(t *testing.T, root string) {
	t.Helper()
	if err := os.Rename(filepath.Join(root, ".content-v1", ".owners-v1"), filepath.Join(t.TempDir(), "markers")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestPurgeContentPredatingOwnershipMarkers(t *testing.T) {
	for _, mode := range []string{"direct", "purge", "prior-purge"} {
		t.Run(mode, func(t *testing.T) {
			p := NewFilesystemPersistence(t.TempDir())
			dir, ref := addContentFixture(t, p, "old", strings.Repeat("private", 18000))
			recent, err := os.ReadFile(filepath.Join(recoveryCacheDir(dir), recentSnapshotName))
			if err != nil {
				t.Fatal(err)
			}
			var snapshot RecentSnapshot
			if err = json.Unmarshal(recent, &snapshot); err != nil || len(snapshot.Entries) != 1 || snapshot.Entries[0].ContentRef == nil {
				t.Fatalf("bad snapshot fixture %v", err)
			}
			display := *snapshot.Entries[0].ContentRef
			if display.Digest == ref.Digest {
				t.Fatal("fixture needs distinct message and event content")
			}
			withoutContentMarkers(t, p.Root)
			switch mode {
			case "direct":
				err = p.Delete(t.Context(), "old")
			case "purge":
				err = p.PurgeWithTombstone(t.Context(), "old", func() error { return nil })
			case "prior-purge":
				if err = os.Rename(dir, filepath.Join(t.TempDir(), "gone")); err != nil {
					t.Fatal(err)
				}
				err = p.RetirePurgedCaches(t.Context(), []string{"old"}, nil, func(string) error { return nil })
			}
			if err != nil {
				t.Fatal(err)
			}
			checkContentPair(t, p.Root, ref, false)
			checkContentPair(t, p.Root, display, false)
		})
	}
}

func TestPurgeHonorsQueueOnlyReference(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	s, err := p.Create(CreateOptions{SessionID: "sent"})
	if err != nil {
		t.Fatal(err)
	}
	image, err := s.ContentStore().Put(t.Context(), bytes.NewReader([]byte("image-bytes")), sessioncontent.Metadata{MediaType: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	other, err := p.Create(CreateOptions{SessionID: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	if err = other.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	inbox, err := sessioninbox.OpenAt("session-id:queued", InboxDirectory(filepath.Join(p.Root, "queued")), sessioninbox.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	item := attachment.ImageInput{Kind: attachment.KindAttachment, Attachment: &attachment.AttachmentRef{Version: attachment.RefVersion, Content: image, Width: 1, Height: 1}}
	_, err = inbox.Enqueue(sessioninbox.EnqueueRequest{Intent: sessioninbox.IntentFollowup, Envelope: sessioninbox.PromptEnvelope{DisplayText: "later", SubmitText: "later", ImageInputs: []attachment.ImageInput{item}}})
	if err != nil {
		t.Fatal(err)
	}
	inbox.Close()
	if err = p.Delete(t.Context(), "sent"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, image, true)
	if err = p.Delete(t.Context(), "queued"); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, image, false)
}

func TestPurgeRetiresLegacyRecoveryWhenOtherEvidenceIsMissing(t *testing.T) {
	for _, mode := range []string{"checkpoint-only", "missing-source", "missing-log", "damaged-tail", "incomplete-staging"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			p := NewFilesystemPersistence(t.TempDir())
			dir, event := addContentFixture(t, p, "old", strings.Repeat("older body ", 18000))
			recent := filepath.Join(recoveryCacheDir(dir), recentSnapshotName)
			data, err := os.ReadFile(recent)
			if err != nil {
				t.Fatal(err)
			}
			var snapshot RecentSnapshot
			if err = json.Unmarshal(data, &snapshot); err != nil || len(snapshot.Entries) != 1 || snapshot.Entries[0].ContentRef == nil {
				t.Fatal(err)
			}
			display := *snapshot.Entries[0].ContentRef
			withoutContentMarkers(t, p.Root)
			log := filepath.Join(dir, currentLogName)
			switch mode {
			case "missing-log":
				if err = os.Remove(log); err != nil {
					t.Fatal(err)
				}
			case "damaged-tail":
				f, e := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0600)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = f.Write([]byte("partial frame")); e != nil {
					t.Fatal(e)
				}
				if e = f.Close(); e != nil {
					t.Fatal(e)
				}
			case "incomplete-staging":
				parent := filepath.Join(p.Root, ".purging")
				if err = os.MkdirAll(parent, 0700); err != nil {
					t.Fatal(err)
				}
				if err = os.Rename(dir, filepath.Join(parent, "old")); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(parent, "old.receipt"), []byte("deepzora-session-purge-v1\nold\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.RemoveAll(recoveryCacheDir(dir)); err != nil {
					t.Fatal(err)
				}
			case "checkpoint-only", "missing-source":
				if err = os.Rename(dir, filepath.Join(t.TempDir(), "gone")); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "checkpoint-only" {
				if err = os.Remove(recent); err != nil {
					t.Fatal(err)
				}
				err = p.RetirePurgedCaches(ctx, []string{"old"}, nil, func(string) error { return nil })
			} else {
				err = p.PurgeWithTombstone(ctx, "old", func() error { return nil })
			}
			if err != nil {
				t.Fatal(err)
			}
			checkContentPair(t, p.Root, event, false)
			checkContentPair(t, p.Root, display, false)
			if _, err = os.Stat(recoveryCacheDir(dir)); !os.IsNotExist(err) {
				t.Fatal("private cache retained")
			}
		})
	}
}

func TestPurgeCannotInferOwnershipFromInvalidSnapshotBody(t *testing.T) {
	p := NewFilesystemPersistence(t.TempDir())
	ctx := t.Context()
	unowned, err := sessioncontent.New(filepath.Join(p.Root, ".content-v1")).Put(ctx, strings.NewReader("not a message"), sessioncontent.Metadata{})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(p.Root, recoveryCacheName, "old")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fake, _ := json.Marshal(RecentSnapshot{Version: recoveryFormatVersion, SessionID: "old", StorageGeneration: "stale", Entries: []PersistentMessage{{Role: "user", MessageID: "different", ContentRef: &unowned}}})
	if err = os.WriteFile(filepath.Join(dir, recentSnapshotName), fake, 0600); err != nil {
		t.Fatal(err)
	}
	if err = p.RetirePurgedCaches(ctx, []string{"old"}, nil, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	checkContentPair(t, p.Root, unowned, true)
}

func TestPurgeRejectsRedirectedServiceCatalogBeforeTombstone(t *testing.T) {
	for _, name := range []string{".subagents", ".content-v1"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			p := NewFilesystemPersistence(t.TempDir())
			created, err := p.Create(CreateOptions{SessionID: "target"})
			if err != nil {
				t.Fatal(err)
			}
			if err = created.Close(ctx); err != nil {
				t.Fatal(err)
			}
			ext := t.TempDir()
			sentinel := filepath.Join(ext, "keep")
			if err = os.WriteFile(sentinel, []byte("outside"), 0600); err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink(ext, filepath.Join(p.Root, name)); err != nil {
				t.Skip(err)
			}
			prepared := false
			err = p.PurgeWithTombstone(ctx, "target", func() error { prepared = true; return nil })
			if prepared || err == nil {
				t.Errorf("unsafe shared root was admitted: prepared=%t err=%v", prepared, err)
			}
			if _, err = os.Stat(filepath.Join(p.Root, "target", "manifest.json")); err != nil {
				t.Error("source removed", err)
			}
			files, err := os.ReadDir(ext)
			if err != nil || len(files) != 1 || files[0].Name() != "keep" {
				t.Errorf("external directory changed: %v", err)
			}
		})
	}
}

func TestPurgeFailedPreparationCannotPublishLegacyOwnership(t *testing.T) {
	ctx := t.Context()
	p := NewFilesystemPersistence(t.TempDir())
	_, _ = addContentFixture(t, p, "old", strings.Repeat("legacy retained", 12000))
	withoutContentMarkers(t, p.Root)
	err := p.PurgeWithTombstone(ctx, "old", func() error { return os.ErrPermission })
	if !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(p.Root, ".content-v1", ".owners-v1")); !os.IsNotExist(err) {
		t.Fatal("unconfirmed deletion created authority over shared data")
	}
}
