package service

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/desktop/internal/workspacestate"
)

func TestCommittedPurgeRetiresOnlyProvenDeletedCaches(t *testing.T) {
	a, ref := lifecycleFixture(t)
	survivor := addLifecycleFixtureSession(t, a, "still-here")
	root := a.desktopSessions.root
	put := func(id string) string {
		t.Helper()
		dir := filepath.Join(root, ".recovery-cache", id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "recent-v1.json")
		if err := os.WriteFile(path, []byte("old private copy"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := a.ArchiveCanonicalSession(survivor); err != nil {
		t.Fatal(err)
	}
	if err := a.ArchiveCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	if err := a.PurgeCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(a.workspaceRegistry().Path())
	if err != nil {
		t.Fatal(err)
	}
	archived := filepath.Join(root, ".recovery-cache", survivor.SessionID, "recent-v1.json")
	archivedBytes, err := os.ReadFile(archived)
	if err != nil {
		t.Fatal(err)
	}
	unknown := put("no-tombstone")
	for _, replay := range []string{"startup", "repeat"} {
		stale := put(ref.SessionID)
		if replay == "startup" {
			err = a.recoverDesktopSessionOperations(t.Context())
		} else {
			err = a.PurgeCanonicalSession(ref)
		}
		if err != nil {
			t.Fatalf("%s: %v", replay, err)
		}
		if _, e := os.Lstat(stale); !os.IsNotExist(e) {
			t.Errorf("%s retained private cache for committed deletion: %v", replay, e)
		}
		for path, want := range map[string][]byte{archived: archivedBytes, unknown: []byte("old private copy"), a.workspaceRegistry().Path(): before} {
			if got, e := os.ReadFile(path); e != nil || !bytes.Equal(got, want) {
				t.Errorf("%s changed unrelated file %s: %v", replay, path, e)
			}
		}
	}
	// A replacement physical session with a reused ID cannot be cleaned on an old receipt.
	if err := os.Mkdir(filepath.Join(root, ref.SessionID), 0700); err != nil {
		t.Fatal(err)
	}
	replacement := put(ref.SessionID)
	if err := a.recoverDesktopSessionOperations(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(replacement); err != nil {
		t.Fatal("stale receipt affected a new physical owner")
	}
}

func TestRecoverySkipsRevokedPurgeReceipt(t *testing.T) {
	a, ref := lifecycleFixture(t)
	if err := a.ArchiveCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	if err := a.PurgeCanonicalSession(ref); err != nil {
		t.Fatal(err)
	}
	rewriteLifecycleRegistry(t, a.workspaceRegistry(), func(s *workspacestate.State) { delete(s.PendingOperations, "purge-"+ref.SessionID) })
	dir := filepath.Join(a.desktopSessions.root, ".recovery-cache", ref.SessionID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.recoverDesktopSessionOperations(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("no completed receipt authorizes cleanup")
	}
}
