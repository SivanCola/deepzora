package sessioninbox

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func displayStore(t *testing.T, dir string) *Store {
	t.Helper()
	st, err := OpenAt("session-id:display", dir, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func TestDisplayAvailableWhileStorageBlocked(t *testing.T) {
	s := displayStore(t, t.TempDir())
	for _, body := range []string{"one", "two", "three", "four"} {
		if _, err := s.Enqueue(EnqueueRequest{Envelope: PromptEnvelope{SubmitText: body}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	// Writers hold mu throughout filesystem calls. Hold it until the reader
	// finishes so taking the same lock on the display path is a hard failure.
	s.mu.Lock()
	defer s.mu.Unlock()
	done := make(chan DisplaySnapshot, 1)
	go func() {
		s.RefreshDisplay()
		done <- s.Display()
	}()
	select {
	case got := <-done:
		if !got.Paused || got.Count != 4 || got.Head[2].Preview != "three" {
			t.Fatalf("display = %+v", got)
		}
		got.Head[0].Preview = "mutated"
		if s.Display().Head[0].Preview != "one" {
			t.Fatal("display leaked mutable state")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("render waiting for a pending transaction")
	}
}

func TestDisplayRefreshObservesExternalUpdatesWithoutRecovery(t *testing.T) {
	dir := t.TempDir()
	first := displayStore(t, dir)
	other := displayStore(t, dir)
	rec, err := other.Enqueue(EnqueueRequest{Envelope: PromptEnvelope{SubmitText: "outside"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := other.ClaimItem(rec.ItemID); err != nil {
		t.Fatal(err)
	}
	if first.Display().Count != 0 {
		t.Fatal("render itself refreshed storage")
	}
	first.RefreshDisplay()
	view := first.Display()
	if view.Count != 1 || view.Head[0].State != StateRunning || view.Head[0].ID != rec.ItemID {
		t.Fatalf("external update not reflected: %+v", view)
	}
	if len(first.CachedSnapshot().Items) != 0 {
		t.Fatal("display read replaced the authoritative cache")
	}
	path := filepath.Join(dir, manifestName)
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	first.RefreshDisplay()
	if first.Display() != view {
		t.Fatal("failed read erased previous display")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{" {
		t.Fatalf("display read repaired a manifest: %q, %v", data, err)
	}
}

func TestSnapshotAmortizesOrphanScans(t *testing.T) {
	dir := t.TempDir()
	s := displayStore(t, dir)
	rec, err := s.Enqueue(EnqueueRequest{Envelope: PromptEnvelope{SubmitText: "keep"}})
	if err != nil {
		t.Fatal(err)
	}
	s.Snapshot() // first valid manifest runs maintenance
	orphan := filepath.Join(dir, blobsDirName, "orphan.json")
	if err := os.WriteFile(orphan, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		s.Snapshot()
		s.RefreshDisplay()
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("repeated metadata reads forced a directory scan: %v", err)
	}
	s.nextOrphanScan = time.Time{}
	s.Snapshot()
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("due maintenance failed to quarantine orphan: %v", err)
	}
	if _, env, err := s.ReadItem(rec.ItemID); err != nil || env.SubmitText != "keep" {
		t.Fatalf("maintenance disturbed live item: %+v %v", env, err)
	}
}
