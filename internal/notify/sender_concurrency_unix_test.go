//go:build darwin || linux

package notify

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestConcurrentPlatformSendersIsolateEnvAndReapChildren(t *testing.T) {
	commandName := "osascript"
	if runtime.GOOS == "linux" {
		commandName = "notify-send"
	}
	binDir := t.TempDir()
	fake := filepath.Join(binDir, commandName)
	script := `#!/bin/sh
tmp="$NOTIFY_TEST_OUT.tmp.$$"
{
  printf 'MARKER=%s\n' "$NOTIFY_TEST_MARKER"
  printf 'HOST=%s\n' "${NOTIFY_HOST_SENTINEL-unset}"
  printf 'SIBLING=%s\n' "${NOTIFY_SIBLING_SENTINEL-unset}"
  printf 'PID=%s\n' "$$"
} > "$tmp"
mv "$tmp" "$NOTIFY_TEST_OUT"
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	pathValue := binDir + string(os.PathListSeparator) + os.Getenv("PATH")
	t.Setenv("PATH", pathValue)
	t.Setenv("NOTIFY_HOST_SENTINEL", "host-secret-should-not-leak")
	t.Setenv("NOTIFY_SIBLING_SENTINEL", "sibling-secret-should-not-leak")

	type fixture struct {
		marker  string
		outPath string
		sender  PlatformSender
	}
	dir := t.TempDir()
	fixtures := []fixture{
		{
			marker:  "INSTANCE_ALPHA",
			outPath: filepath.Join(dir, "alpha.txt"),
			sender: NewPlatformSenderWithEnv(func() []string {
				return []string{
					"PATH=" + pathValue,
					"NOTIFY_TEST_MARKER=INSTANCE_ALPHA",
					"NOTIFY_TEST_OUT=" + filepath.Join(dir, "alpha.txt"),
				}
			}),
		},
		{
			marker:  "INSTANCE_BETA",
			outPath: filepath.Join(dir, "beta.txt"),
			sender: NewPlatformSenderWithEnv(func() []string {
				return []string{
					"PATH=" + pathValue,
					"NOTIFY_TEST_MARKER=INSTANCE_BETA",
					"NOTIFY_TEST_OUT=" + filepath.Join(dir, "beta.txt"),
				}
			}),
		},
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(fixtures))
	for _, f := range fixtures {
		wg.Add(1)
		go func(f fixture) {
			defer wg.Done()
			if err := f.sender.Send(Message{Title: "Deepzora", Body: "concurrent notify"}); err != nil {
				errs <- err
			}
		}(f)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("send notification: %v", err)
	}
	outputs := make([]string, len(fixtures))
	for i, f := range fixtures {
		deadline := time.Now().Add(10 * time.Second)
		for {
			raw, err := os.ReadFile(f.outPath)
			if err == nil && strings.Contains(string(raw), "PID=") {
				outputs[i] = string(raw)
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s notification helper did not write %s: %q err=%v", f.marker, f.outPath, string(raw), err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	for i, f := range fixtures {
		out := outputs[i]
		other := fixtures[1-i]
		if !strings.Contains(out, "MARKER="+f.marker) {
			t.Fatalf("%s output missing own marker: %q", f.marker, out)
		}
		if strings.Contains(out, other.marker) || strings.Contains(out, other.outPath) {
			t.Fatalf("%s output leaked sibling env: %q", f.marker, out)
		}
		if !strings.Contains(out, "HOST=unset") || !strings.Contains(out, "SIBLING=unset") {
			t.Fatalf("%s inherited host/sibling sentinel: %q", f.marker, out)
		}
		pid := 0
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if strings.HasPrefix(line, "PID=") {
				pid, _ = strconv.Atoi(strings.TrimPrefix(line, "PID="))
			}
		}
		if pid <= 0 {
			t.Fatalf("%s helper pid missing: %q", f.marker, out)
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			killErr := syscall.Kill(pid, 0)
			if errors.Is(killErr, syscall.ESRCH) {
				break
			}
			if killErr != nil && !errors.Is(killErr, syscall.EPERM) {
				t.Fatalf("%s helper exit probe: %v", f.marker, killErr)
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s notification helper pid %d still alive", f.marker, pid)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if _, err := exec.LookPath(commandName); err != nil {
		t.Fatalf("fake notification command unavailable: %v", err)
	}
	if got := os.Getenv("NOTIFY_HOST_SENTINEL"); got != "host-secret-should-not-leak" {
		t.Fatalf("host environment changed: %q", got)
	}
}
