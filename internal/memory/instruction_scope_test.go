package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadInstanceSkipsHostHomeConventionImports(t *testing.T) {
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	hostDir := filepath.Join(hostHome, ".claude")
	if err := os.MkdirAll(hostDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostDir, "sentinel.md"), []byte("HOST MEMORY SENTINEL"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	userDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(userDir, "DEEPZORA.md"), []byte("# Instance\n@~/.claude/sentinel.md\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	set := Load(Options{
		CWD:                     root,
		UserDir:                 userDir,
		SkipUserHomeConventions: true,
		LookupEnv:               func(string) string { return "" },
	})
	if !set.SkipUserHomeConventions {
		t.Fatal("memory set did not retain SkipUserHomeConventions")
	}
	for _, doc := range set.Docs {
		if strings.Contains(doc.Body, "HOST MEMORY SENTINEL") {
			t.Fatalf("instance memory imported host sentinel: %+v", set.Docs)
		}
	}
	legacy := Load(Options{CWD: root, UserDir: userDir})
	found := false
	for _, doc := range legacy.Docs {
		if strings.Contains(doc.Body, "HOST MEMORY SENTINEL") {
			found = true
		}
	}
	if !found {
		t.Fatal("legacy memory load did not exercise host-home import")
	}
}
