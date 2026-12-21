package service

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/session"
)

// Inspect the disposable store itself, since deleting a session can make leaked
// content unreachable through all of the normal history APIs.
func purgeMarkerFiles(t *testing.T, root, marker string) []string {
	t.Helper()
	var matches []string
	store := os.DirFS(root)
	err := fs.WalkDir(store, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := fs.ReadFile(store, path)
		if err == nil && bytes.Contains(data, []byte(marker)) {
			matches = append(matches, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func TestPurgeCanonicalSessionRemovesContentAfterLastOwner(t *testing.T) {
	app, victim := lifecycleFixture(t)
	survivor := addLifecycleFixtureSession(t, app, "surviving-owner")
	root := app.desktopSessions.root
	const (
		private = "purge-victim-only-payload"
		shared  = "purge-shared-payload"
		recent  = "purge-victim-recovery-message"
	)
	// Identical message IDs and bodies produce the same external event payload.
	large := strings.Repeat("x", 128<<10)
	for _, ref := range []session.SessionRef{victim, survivor} {
		runtime, release := reopenLifecycleFixture(t, app, ref)
		appendSessionTestMessage(t, runtime, "shared", provider.Message{ID: "shared", Role: provider.RoleAssistant, Content: shared + large})
		if ref == victim {
			appendSessionTestMessage(t, runtime, "private", provider.Message{ID: "private", Role: provider.RoleAssistant, Content: private + large})
			appendSessionTestMessage(t, runtime, "recent", provider.Message{ID: "recent", Role: provider.RoleUser, Content: recent})
		}
		release()
	}

	requireReadable := func(ref session.SessionRef, id, content string) {
		t.Helper()
		snapshot, err := app.desktopSessionService("").Query().Snapshot(t.Context(), ref)
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range snapshot.Projection.Messages {
			if message.ID == id && message.Content == content {
				return
			}
		}
		t.Fatalf("%s lost message %q", ref.SessionID, id)
	}
	requireRemoved := func(ref session.SessionRef, markers ...string) {
		t.Helper()
		if _, err := os.Lstat(filepath.Join(root, ".recovery-cache", ref.SessionID)); !os.IsNotExist(err) {
			t.Errorf("%s private recovery directory still present: %v", ref.SessionID, err)
		}
		for _, marker := range markers {
			if files := purgeMarkerFiles(t, root, marker); len(files) != 0 {
				t.Errorf("after purging %s, %q remains in %v", ref.SessionID, marker, files)
			}
		}
	}

	if err := app.ArchiveCanonicalSession(victim); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{private, shared} {
		if files := purgeMarkerFiles(t, filepath.Join(root, ".content-v1", "objects"), marker); len(files) == 0 {
			t.Fatalf("archived session lost external content for %q", marker)
		}
	}
	if files := purgeMarkerFiles(t, filepath.Join(root, ".recovery-cache", victim.SessionID), recent); len(files) == 0 {
		t.Fatal("archived session lost its recent recovery message")
	}
	if err := app.RestoreCanonicalSession(victim); err != nil {
		t.Fatal(err)
	}
	requireReadable(victim, "private", private+large)
	if err := app.ArchiveCanonicalSession(victim); err != nil {
		t.Fatal(err)
	}
	if err := app.PurgeCanonicalSession(victim); err != nil {
		t.Fatal(err)
	}
	requireRemoved(victim, private, recent)
	if err := app.PurgeCanonicalSession(victim); err != nil {
		t.Fatalf("repeat purge: %v", err)
	}
	requireReadable(survivor, "shared", shared+large)
	if err := app.ArchiveCanonicalSession(survivor); err != nil {
		t.Fatal(err)
	}
	if err := app.PurgeCanonicalSession(survivor); err != nil {
		t.Fatal(err)
	}
	requireRemoved(survivor, shared)
}
