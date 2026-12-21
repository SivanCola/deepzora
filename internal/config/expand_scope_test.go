package config

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSetExpansionLookupScopesPluginAndSkillExpansion(t *testing.T) {
	t.Setenv("WP04_EXPAND_TOKEN", "host-sentinel")
	cfg := Default()
	cfg.Plugins = []PluginEntry{{
		Name:    "svc",
		Type:    "http",
		URL:     "https://example.invalid/${WP04_EXPAND_TOKEN}",
		Headers: map[string]string{"Authorization": "Bearer ${WP04_EXPAND_TOKEN}"},
	}}
	cfg.Skills.Paths = []string{"/skills/${WP04_EXPAND_TOKEN}"}
	cfg.SetExpansionLookup(func(name string) string {
		if name == "WP04_EXPAND_TOKEN" {
			return "injected-token"
		}
		return ""
	})
	expanded := cfg.Plugins[0].ExpandedPlugin()
	if strings.Contains(expanded.URL, "host-sentinel") || !strings.Contains(expanded.URL, "injected-token") {
		t.Fatalf("expanded plugin URL = %q, want injected token", expanded.URL)
	}
	if got := expanded.Headers["Authorization"]; got != "Bearer injected-token" {
		t.Fatalf("expanded plugin header = %q", got)
	}
	paths := cfg.SkillCustomPaths()
	if len(paths) != 1 || !strings.Contains(paths[0], "injected-token") || strings.Contains(paths[0], "host-sentinel") {
		t.Fatalf("skill custom paths = %v, want injected token", paths)
	}
	cfg.Sandbox.AllowWrite = []string{"/write/${WP04_EXPAND_TOKEN}"}
	cfg.Sandbox.ForbidRead = []string{"/read/${WP04_EXPAND_TOKEN}"}
	allow := cfg.AllowWriteRoots()
	if len(allow) != 1 || !strings.Contains(allow[0], "injected-token") || strings.Contains(allow[0], "host-sentinel") {
		t.Fatalf("sandbox allow_write = %v, want injected token", allow)
	}
	writable := cfg.writableRoots("/workspace")
	writableFound := false
	for _, root := range writable {
		if strings.Contains(root, "host-sentinel") {
			t.Fatalf("writableRoots leaked host token: %v", writable)
		}
		if strings.Contains(root, "injected-token") {
			writableFound = true
		}
	}
	if !writableFound {
		t.Fatalf("writableRoots = %v, want injected token root", writable)
	}
	cfg.Network.Proxy.Password = "${WP04_EXPAND_TOKEN}"
	if got := cfg.NetworkProxySpec().Password; got != "injected-token" {
		t.Fatalf("proxy password = %q, want injected token", got)
	}
	forbid := cfg.ForbidReadRootsForRoot("/workspace")
	if len(forbid) != 1 || !strings.Contains(forbid[0], "injected-token") || strings.Contains(forbid[0], "host-sentinel") {
		t.Fatalf("sandbox forbid_read = %v, want injected token", forbid)
	}
	legacy := Default()
	legacy.Plugins = []PluginEntry{{Name: "svc", Type: "http", URL: "https://example.invalid/${WP04_EXPAND_TOKEN}"}}
	if got := legacy.Plugins[0].ExpandedPlugin().URL; !strings.Contains(got, "host-sentinel") {
		t.Fatalf("legacy expansion did not read process env: %q", got)
	}
	legacy.Sandbox.AllowWrite = []string{"/write/${WP04_EXPAND_TOKEN}"}
	if got := legacy.AllowWriteRoots(); len(got) != 1 || !strings.Contains(got[0], "host-sentinel") {
		t.Fatalf("legacy sandbox expansion = %v, want process env token", got)
	}
	legacy.Network.Proxy.Password = "${WP04_EXPAND_TOKEN}"
	if got := legacy.NetworkProxySpec().Password; got != "host-sentinel" {
		t.Fatalf("legacy proxy password = %q, want process env token", got)
	}
}

func TestWritableRootsUseInjectedHostHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows sandbox has no host writable home cache directories")
	}
	hostHome := t.TempDir()
	injectedHome := t.TempDir()
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	cfg := Default()
	cfg.SetExpansionLookup(func(name string) string {
		if name == "HOME" || name == "USERPROFILE" {
			return injectedHome
		}
		return ""
	})
	writable := strings.Join(cfg.writableRoots("/workspace"), "\n")
	if !strings.Contains(writable, injectedHome) {
		t.Fatalf("writableRoots = %v, want injected home caches", writable)
	}
	if strings.Contains(writable, hostHome) {
		t.Fatalf("writableRoots leaked host home %q: %v", hostHome, writable)
	}
	empty := Default()
	empty.SetExpansionLookup(func(string) string { return "" })
	emptyWritable := strings.Join(empty.writableRoots("/workspace"), "\n")
	if strings.Contains(emptyWritable, hostHome) {
		t.Fatalf("empty injected lookup leaked host home %q: %v", hostHome, emptyWritable)
	}
	if strings.Contains(emptyWritable, filepath.Join(hostHome, ".cache")) || strings.Contains(emptyWritable, filepath.Join(hostHome, "Library", "Caches")) {
		t.Fatalf("empty injected lookup added host caches: %s", emptyWritable)
	}
}

func TestProjectProgramWithoutWordsHasNoFilesOrHostReads(t *testing.T) {
	ws := t.TempDir()
	program := NewProjectProgram(ProjectProgramShell, "shell", "shell", ws, ws, "decl", nil)
	if len(program.Files) != 0 {
		t.Fatalf("program without words files = %v, want none", program.Files)
	}
	withEmpty := NewProjectProgramWithRoots(ProjectProgramShell, "shell", "shell", ws, ws, "decl", []string{}, nil)
	if program.Digest != withEmpty.Digest || len(withEmpty.Files) != 0 {
		t.Fatalf("empty roots changed digest: %s vs %s", program.Digest, withEmpty.Digest)
	}
}

func TestProjectProgramFilesUseInjectedHostCaches(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX cache root fixture")
	}
	rootBase := "/var/tmp"
	if runtime.GOOS == "darwin" {
		rootBase = "/private/var/tmp"
	}
	root, err := os.MkdirTemp(rootBase, "deepzora-config-home-")
	if err != nil {
		t.Skipf("no non-temporary host root: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	hostHome := filepath.Join(root, "host-home")
	injectedHome := filepath.Join(root, "injected-home")
	t.Setenv("HOME", hostHome)
	t.Setenv("USERPROFILE", hostHome)
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")
	makeProgram := func(home string) string {
		dir := filepath.Join(home, ".cache", "tool")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "tool.exe")
		if err := os.WriteFile(file, []byte("binary"), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	injectedFile := makeProgram(injectedHome)
	hostFile := makeProgram(hostHome)
	cfg := Default()
	cfg.SetExpansionLookup(func(name string) string {
		if name == "HOME" || name == "USERPROFILE" {
			return injectedHome
		}
		return ""
	})
	ws := t.TempDir()
	program := cfg.newProjectProgram(ProjectProgramShell, "shell", "shell", ws, ws, "decl", []string{injectedFile, hostFile})
	if !slices.Contains(program.Files, injectedFile) {
		t.Fatalf("injected host cache file %q not included: %v", injectedFile, program.Files)
	}
	if slices.Contains(program.Files, hostFile) {
		t.Fatalf("process host cache file %q leaked into program files: %v", hostFile, program.Files)
	}
	legacy := NewProjectProgram(ProjectProgramShell, "shell", "shell", ws, ws, "decl", []string{injectedFile, hostFile})
	if len(legacy.Files) != 0 {
		t.Fatalf("legacy program files = %v, want no process or injected host cache reads", legacy.Files)
	}
}
