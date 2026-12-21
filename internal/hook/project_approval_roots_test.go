package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectHooksProgramUsesInjectedWritableRoots(t *testing.T) {
	base, err := os.MkdirTemp("/private/var/tmp", "deepzora-hook-roots-")
	if err != nil {
		t.Skip("needs a non-temp directory outside os.TempDir")
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	caches := filepath.Join(base, "caches")
	script := filepath.Join(caches, "hooks", "run.sh")
	if err := os.MkdirAll(filepath.Dir(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("echo one\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	proj := t.TempDir()
	writeSettings(t, proj, `{"hooks":{"Stop":[{"command":"sh `+filepath.ToSlash(script)+`"}]}}`)

	legacy := LoadOptions{ProjectRoot: proj, HomeDir: home}
	if program, ok := PendingProjectHooks(legacy); !ok || slicesContains(program.Files, script) {
		t.Fatalf("legacy roots should skip the injected cache file: %+v", program.Files)
	}
	opts := LoadOptions{ProjectRoot: proj, HomeDir: home, WritableRoots: []string{proj, os.TempDir(), caches}}
	program, ok := PendingProjectHooks(opts)
	if !ok || !slicesContains(program.Files, script) {
		t.Fatalf("injected roots did not include the cache script: %+v", program.Files)
	}
	if err := ApproveProjectHooks(opts); err != nil {
		t.Fatal(err)
	}
	if got := Load(opts); len(got) != 1 {
		t.Fatalf("approved hook with injected roots = %+v, want one", got)
	}
	if got := Load(legacy); len(got) != 0 {
		t.Fatalf("legacy roots loaded a hook approved under injected roots: %+v", got)
	}
	if err := os.WriteFile(script, []byte("echo two\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := Load(opts); len(got) != 0 {
		t.Fatalf("hook ran after its injected-root script changed: %+v", got)
	}
}

func slicesContains(items []string, want string) bool {
	for _, item := range items {
		if item == want || strings.TrimPrefix(item, "/private") == want || strings.TrimPrefix(want, "/private") == item {
			return true
		}
	}
	return false
}
