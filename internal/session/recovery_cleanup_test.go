package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
)

func TestDeletionRetiresPrivateRecoveryAndPreservesFork(t *testing.T) {
	for _, mode := range []string{"delete", "purge"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			p := NewFilesystemPersistence(root)
			parentDir, childDir := filepath.Join(root, "parent"), filepath.Join(root, "child")
			parent, err := Open(parentDir, "parent")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = parent.Close(t.Context()) })
			const short = "private-recent-message"
			large := "shared-payload-" + strings.Repeat("m", v4InlinePayloadBytes+1234)
			payload := func(id, text string) json.RawMessage {
				data, e := json.Marshal(map[string]any{"message": provider.Message{ID: id, Role: provider.RoleUser, Content: text}})
				if e != nil {
					t.Fatal(e)
				}
				return data
			}
			turn, err := parent.Append(t.Context(), Batch{OperationID: "one", TurnID: "turn-1", Events: []Event{
				{Kind: "turn/start"}, {Kind: "message/complete", Payload: payload("shared", large)}, {Kind: "turn/end", Payload: json.RawMessage(`{"status":"completed"}`)},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = parent.Fork(t.Context(), childDir, "child", turn.LastSequence()); err != nil {
				t.Fatal(err)
			}
			if _, err = parent.Append(t.Context(), Batch{OperationID: "two", Events: []Event{{Kind: "message/complete", Payload: payload("private", short)}}}); err != nil {
				t.Fatal(err)
			}
			if err = parent.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			cache := recoveryCacheDir(parentDir)
			recent, err := os.ReadFile(filepath.Join(cache, recentSnapshotName))
			if err != nil || !bytes.Contains(recent, []byte(short)) {
				t.Fatalf("missing private test message before removal: %v", err)
			}
			if _, err = os.Stat(filepath.Join(cache, recoveryDBName)); err != nil {
				t.Fatal(err)
			}
			child, err := Open(childDir, "child")
			if err != nil {
				t.Fatal(err)
			}
			if err = child.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			sibling := filepath.Join(recoveryCacheDir(childDir), recoveryDBName)
			before, err := os.ReadFile(sibling)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "delete" {
				err = p.Delete(t.Context(), "parent")
			} else {
				refused := errors.New("refused")
				if e := p.PurgeWithTombstone(t.Context(), "parent", func() error { return refused }); !errors.Is(e, refused) {
					t.Fatal(e)
				}
				if got, e := os.ReadFile(filepath.Join(cache, recentSnapshotName)); e != nil || !bytes.Equal(got, recent) {
					t.Fatal("failed preparation touched recovery")
				}
				err = p.PurgeWithTombstone(t.Context(), "parent", func() error { return nil })
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = os.Lstat(cache); !os.IsNotExist(err) {
				t.Fatalf("private recovery directory survived %s: %v", mode, err)
			}
			if after, e := os.ReadFile(sibling); e != nil || !bytes.Equal(before, after) {
				t.Fatalf("sibling recovery changed: %v", e)
			}
			// Force verification from the fork's own frames and shared content objects.
			if err = os.Rename(recoveryCacheDir(childDir), filepath.Join(root, "offline-test-copy")); err != nil {
				t.Fatal(err)
			}
			child, err = Open(childDir, "child")
			if err != nil {
				t.Fatal(err)
			}
			defer child.Close(t.Context())
			messages := child.DeriveMessages()
			if len(messages) != 1 || messages[0].Content != large {
				t.Fatal("surviving fork lost shared content or gained a later private message")
			}
		})
	}
}

func TestDeletionRefusesRedirectedRecoveryParent(t *testing.T) {
	for _, mode := range []string{"delete", "purge"} {
		t.Run(mode, func(t *testing.T) {
			root, outside := t.TempDir(), t.TempDir()
			p := NewFilesystemPersistence(root)
			s, err := p.Create(CreateOptions{SessionID: "target"})
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, ".recovery-cache")
			if err = os.Rename(path, filepath.Join(root, "offline-test-copy")); err != nil {
				t.Fatal(err)
			}
			if err = os.Mkdir(filepath.Join(outside, "target"), 0700); err != nil {
				t.Fatal(err)
			}
			sentinel := filepath.Join(outside, "target", recentSnapshotName)
			if err = os.WriteFile(sentinel, []byte("untouched"), 0600); err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink(outside, path); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			prepared := false
			if mode == "delete" {
				err = p.Delete(t.Context(), "target")
			} else {
				err = p.PurgeWithTombstone(t.Context(), "target", func() error { prepared = true; return nil })
			}
			if err == nil || prepared {
				t.Fatal("unsafe cache parent accepted")
			}
			if _, e := os.Stat(filepath.Join(root, "target", "manifest.json")); e != nil {
				t.Fatal("unpublished delete removed source")
			}
			if b, e := os.ReadFile(sentinel); e != nil || string(b) != "untouched" {
				t.Fatal("outside file changed")
			}
		})
	}
}
