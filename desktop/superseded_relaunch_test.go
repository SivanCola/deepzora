package service

import (
	"path/filepath"
	"testing"
)

func TestSupersededRelaunchSkipsDevAndUnknownExecutables(t *testing.T) {
	t.Setenv("DEEPZORA_DEV", "1")
	if supersededDesktopNeedsRelaunch(filepath.Join(t.TempDir(), "Deepzora")) {
		t.Fatal("development build must never relaunch as superseded")
	}
	t.Setenv("DEEPZORA_DEV", "")
	if supersededDesktopNeedsRelaunch(filepath.Join(t.TempDir(), "missing", "Deepzora")) {
		t.Fatal("unrecognized executable path must not be treated as superseded")
	}
}
