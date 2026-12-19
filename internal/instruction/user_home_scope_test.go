package instruction

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkipUserHomeConventionsRejectsHostHomeImports(t *testing.T) {
	hostHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	hostDir := filepath.Join(hostHome, ".deepzora")
	if err := os.MkdirAll(hostDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinelPath := filepath.Join(hostDir, "sentinel.md")
	if err := os.WriteFile(sentinelPath, []byte("HOST INSTRUCTION SENTINEL"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	userDir := t.TempDir()
	doc := "# Instance docs\n@~/.deepzora/sentinel.md\n@" + filepath.ToSlash(sentinelPath) + "\n"
	if err := os.WriteFile(filepath.Join(userDir, "DEEPZORA.md"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := Resolve(ResolveOptions{WorkspaceRoot: root, TargetDir: root, UserDir: userDir})
	if !documentsContain(legacy.Documents, "HOST INSTRUCTION SENTINEL") {
		t.Fatalf("legacy resolution did not exercise host-home import: %+v", legacy.Documents)
	}
	isolated := Resolve(ResolveOptions{WorkspaceRoot: root, TargetDir: root, UserDir: userDir, SkipUserHomeConventions: true})
	if documentsContain(isolated.Documents, "HOST INSTRUCTION SENTINEL") {
		t.Fatalf("skip-home resolution imported host sentinel: %+v", isolated.Documents)
	}
	if !documentsContain(isolated.Documents, "Instance docs") {
		t.Fatalf("instance document body missing: %+v", isolated.Documents)
	}
	rejected := false
	for _, d := range isolated.Diagnostics {
		if d.Code == "import_outside_source" && strings.Contains(d.SourcePath, "DEEPZORA.md") {
			rejected = true
		}
	}
	if !rejected {
		t.Fatalf("isolated resolution diagnostics = %+v, want import_outside_source", isolated.Diagnostics)
	}
}

func documentsContain(docs []Document, needle string) bool {
	for _, doc := range docs {
		if strings.Contains(doc.Body, needle) {
			return true
		}
	}
	return false
}
