package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/filelock"
)

func TestDesktopZoomFactorUsesUserStateFile(t *testing.T) {
	isolateDesktopUserDirs(t)
	path := zoomFactorPath()
	if filepath.Base(path) != "desktop-zoom.json" || filepath.Dir(path) != config.MemoryUserDir() {
		t.Fatalf("zoom factor path = %q, want desktop-zoom.json under user state", path)
	}
	app := NewApp()
	if err := app.SetDesktopZoomFactor(1.25); err != nil {
		t.Fatalf("SetDesktopZoomFactor: %v", err)
	}
	if zf, ok := loadZoomFactor(); !ok || zf != 1.25 {
		t.Fatalf("loadZoomFactor = %v, %v; want 1.25, true", zf, ok)
	}
	raw, err := readFileUTF8(path)
	if err != nil || !strings.Contains(string(raw), `"zoomFactor":1.25`) {
		t.Fatalf("desktop-zoom.json = %s, err=%v", raw, err)
	}
	if got := app.GetDesktopZoomFactor(); got != 1.25 {
		t.Fatalf("GetDesktopZoomFactor = %v, want 1.25", got)
	}
}

func TestForkOperationsJournalUsesUserStateFile(t *testing.T) {
	isolateDesktopUserDirs(t)
	path := forkOperationsPath()
	if filepath.Base(path) != "fork-operations.json" || filepath.Dir(path) != config.MemoryUserDir() {
		t.Fatalf("fork journal path = %q, want fork-operations.json under user state", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	journal := forkOperationJournal{Operations: []forkOperation{{
		OperationID:      "op-1",
		Surface:          "desktop",
		TabID:            "tab-1",
		SourceSessionID:  "session-1",
		TurnID:           "turn-1",
		BoundarySequence: 7,
		State:            "pending",
	}}}
	if err := saveForkOperations(path, journal); err != nil {
		t.Fatalf("saveForkOperations: %v", err)
	}
	loaded, err := loadForkOperations(path)
	if err != nil || len(loaded.Operations) != 1 || loaded.Operations[0].OperationID != "op-1" || loaded.Operations[0].BoundarySequence != 7 {
		t.Fatalf("loaded fork journal = %+v, err=%v", loaded, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("fork-operations.json missing: %v", err)
	}
}

func TestMCPRegistryCacheUsesExplicitCacheFile(t *testing.T) {
	isolateDesktopUserDirs(t)
	path := mcpRegistryCachePath()
	if path == "" || filepath.Base(path) != "mcp-registry-v0.1.json" || filepath.Dir(path) != config.CacheDir() {
		t.Fatalf("mcp registry cache path = %q, want mcp-registry-v0.1.json under instance cache", path)
	}
}

func TestTeamReviewStateUsesMemoryReviewFile(t *testing.T) {
	isolateDesktopUserDirs(t)
	path := teamReviewStatePath()
	if filepath.Base(path) != "review.json" || !strings.HasSuffix(filepath.ToSlash(path), "memory/review.json") {
		t.Fatalf("team review state path = %q, want team memory/review.json", path)
	}
	epoch := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	state := teamReviewState{
		SchemaVersion: 1,
		Epoch:         epoch,
		Sessions:      map[string]teamReviewPosition{"s-1": {Through: 4, Generation: "g-1"}},
		Groups:        map[string]int64{"group-1": 2},
		Status:        []TeamMemoryReviewStatus{{AgentID: "agent-1", Outcome: "ok", Added: 1}},
	}
	if err := saveTeamReviewState(state); err != nil {
		t.Fatalf("saveTeamReviewState: %v", err)
	}
	loaded, err := loadTeamReviewState(epoch)
	if err != nil || loaded.Sessions["s-1"].Through != 4 || loaded.Sessions["s-1"].Generation != "g-1" || loaded.Groups["group-1"] != 2 {
		t.Fatalf("loaded team review state = %+v, err=%v", loaded, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("review.json missing: %v", err)
	}
}

func TestRunWebSerializesOnServiceLock(t *testing.T) {
	isolateDesktopUserDirs(t)
	previousSubdir := desktopStateSubdir
	t.Cleanup(func() { desktopStateSubdir = previousSubdir })
	desktopStateSubdir = "web-ui"
	lockPath := filepath.Join(desktopConfigDir(), "service.lock")
	if filepath.Base(lockPath) != "service.lock" {
		t.Fatalf("web service lock path = %q, want service.lock", lockPath)
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		t.Fatal(err)
	}
	lockCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	release, err := filelock.Acquire(lockCtx, lockPath)
	cancel()
	if err != nil {
		t.Fatalf("acquire existing service lock: %v", err)
	}
	defer release()
	assets := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}}
	err = RunWeb(context.Background(), WebOptions{}, assets)
	if err == nil || !strings.Contains(err.Error(), "another Web workspace is running") {
		t.Fatalf("RunWeb with service.lock held = %v, want serialized rejection", err)
	}
}
