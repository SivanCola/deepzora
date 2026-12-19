package hook

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeFakeHookShell(t *testing.T, dir, name string) {
	t.Helper()
	script := "#!/bin/sh\nprintf 'INJECTED:%s' \"$2\"\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestHookShellResolutionUsesInjectedEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake shell script")
	}
	dir := t.TempDir()
	writeFakeHookShell(t, dir, "bash")
	spawner := NewDefaultSpawner(RuntimeOptions{ProcessEnv: func() []string {
		return []string{"PATH=" + dir}
	}})
	result := spawner(context.Background(), SpawnInput{
		Mode: ExecutionShell, Shell: "bash", Command: "host-command", Timeout: 5 * time.Second,
	})
	if result.SpawnErr != nil || result.ExitCode != 0 || !strings.Contains(result.Stdout, "INJECTED:host-command") {
		t.Fatalf("hook shell result = %+v, want injected bash output", result)
	}

	empty := NewDefaultSpawner(RuntimeOptions{ProcessEnv: func() []string { return nil }})
	refused := empty(context.Background(), SpawnInput{
		Mode: ExecutionShell, Shell: "bash", Command: "host-command", Timeout: 5 * time.Second,
	})
	if refused.SpawnErr == nil {
		t.Fatalf("empty injected PATH should not fall back to host bash: %+v", refused)
	}
}
