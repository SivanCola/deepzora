package service

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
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
