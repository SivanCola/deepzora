package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

// runFakeLSPHelper serves minimal LSP responses for tests that exercise the
// real subprocess launch path without installing a language server.
func runFakeLSPHelper() {
	br := bufio.NewReader(os.Stdin)
	for {
		body, err := readFrame(br)
		if err != nil {
			return
		}
		var msg inMsg
		if json.Unmarshal(body, &msg) != nil {
			continue
		}
		if msg.Method == "exit" {
			return
		}
		if msg.ID == nil {
			continue
		}
		var result any = struct{}{}
		if msg.Method == "initialize" {
			result = map[string]any{"capabilities": map[string]any{}}
		}
		raw, err := json.Marshal(outMsg{JSONRPC: "2.0", ID: msg.ID, Result: result})
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(raw), raw); err != nil {
			return
		}
	}
}

// Two engine instances spawn real LSP helper subprocesses concurrently with
// distinct injected environments. Each helper must see only its own instance
// environment, and concurrent Close must retire both processes.
func TestConcurrentManagersSpawnIsolatedLSPHelpersAndExit(t *testing.T) {
	t.Setenv("DEEPZORA_LSP_HOST_ONLY", "host-secret-marker")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	specs := map[string]ServerSpec{
		"go": {Command: exe, Args: []string{"-test.run=^$"}, LanguageID: "go", Extensions: []string{".go"}},
	}
	envFor := func(instance, home string) func() []string {
		return func() []string {
			return []string{
				"PATH=" + os.Getenv("PATH"),
				"HOME=" + home,
				"DEEPZORA_LSP_TEST_HELPER=1",
				"DEEPZORA_LSP_INSTANCE=" + instance,
			}
		}
	}
	homeA, homeB := t.TempDir(), t.TempDir()
	mA := NewManagerWithEnv(t.TempDir(), specs, envFor("A", homeA))
	mB := NewManagerWithEnv(t.TempDir(), specs, envFor("B", homeB))
	cA, err := mA.resolve("a.go")
	if err != nil {
		mA.Close()
		t.Fatalf("resolve instance A: %v", err)
	}
	cB, err := mB.resolve("b.go")
	if err != nil {
		mA.Close()
		mB.Close()
		t.Fatalf("resolve instance B: %v", err)
	}
	envA := strings.Join(cA.cmd.Env, "\n")
	envB := strings.Join(cB.cmd.Env, "\n")
	for name, env := range map[string]string{"A": envA, "B": envB} {
		if strings.Contains(env, "DEEPZORA_LSP_HOST_ONLY=") {
			t.Fatalf("helper %s inherited host-only environment: %v", name, env)
		}
	}
	if !strings.Contains(envA, "DEEPZORA_LSP_INSTANCE=A") || strings.Contains(envA, "DEEPZORA_LSP_INSTANCE=B") {
		t.Fatalf("helper A environment = %v", cA.cmd.Env)
	}
	if !strings.Contains(envB, "DEEPZORA_LSP_INSTANCE=B") || strings.Contains(envB, "DEEPZORA_LSP_INSTANCE=A") {
		t.Fatalf("helper B environment = %v", cB.cmd.Env)
	}
	if cA.cmd.Process == nil || cB.cmd.Process == nil || cA.cmd.Process.Pid == cB.cmd.Process.Pid {
		t.Fatalf("helpers did not get distinct processes: A=%v B=%v", cA.cmd.Process, cB.cmd.Process)
	}

	var wg sync.WaitGroup
	for _, m := range []*Manager{mA, mB} {
		wg.Add(1)
		go func(m *Manager) {
			defer wg.Done()
			m.Close()
		}(m)
	}
	wg.Wait()
	if cA.cmd.ProcessState == nil || cB.cmd.ProcessState == nil {
		t.Fatalf("LSP helpers remain running after Close: A=%v B=%v", cA.cmd.ProcessState, cB.cmd.ProcessState)
	}
}
