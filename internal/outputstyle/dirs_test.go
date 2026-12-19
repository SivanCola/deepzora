package outputstyle

import (
	"path/filepath"
	"testing"
)

func TestDirsForRootUsesExplicitInstanceAndWorkspace(t *testing.T) {
	t.Setenv("DEEPZORA_HOME", filepath.Join(t.TempDir(), "global-sentinel"))
	root := filepath.Join(t.TempDir(), "workspace")
	home := filepath.Join(t.TempDir(), "instance")
	got := DirsForRoot(root, home)
	want := []string{
		filepath.Join(home, "output-styles"),
		filepath.Join(root, ".claude", "output-styles"),
		filepath.Join(root, ".agent", "output-styles"),
		filepath.Join(root, ".agents", "output-styles"),
		filepath.Join(root, ".deepzora", "output-styles"),
	}
	if len(got) != len(want) {
		t.Fatalf("DirsForRoot = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("DirsForRoot[%d] = %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}
}
