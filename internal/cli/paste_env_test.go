package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const pasteEnvHelperFlag = "GO_WANT_DEEPZORA_PASTE_ENV_HELPER"

func TestPasteEnvHelperProcess(t *testing.T) {
	if os.Getenv(pasteEnvHelperFlag) != "1" {
		return
	}
	_, _ = fmt.Fprint(os.Stdout, "paste-ok")
	os.Exit(0)
}

func TestPasteHelpersUseInstanceEnv(t *testing.T) {
	t.Setenv("DEEPZORA_PASTE_SECRET_TOKEN", "inherit")
	old := newPasteCommand
	var captured *exec.Cmd
	newPasteCommand = func(string, ...string) *exec.Cmd {
		captured = exec.Command(os.Args[0], "-test.run=^TestPasteEnvHelperProcess$")
		return captured
	}
	t.Cleanup(func() { newPasteCommand = old })
	wantPath := "PATH=/usr/bin:/bin"
	out, err := readTmuxBufferWithEnv(func() []string { return []string{wantPath, pasteEnvHelperFlag + "=1"} })
	if err != nil || out != "paste-ok" {
		t.Fatalf("readTmuxBufferWithEnv = %q, %v", out, err)
	}
	env := strings.Join(captured.Env, "\n")
	if strings.Contains(env, "DEEPZORA_PASTE_SECRET_TOKEN=") {
		t.Fatal("paste helper inherited credential-like variable from process env")
	}
	if !strings.Contains(env, wantPath) {
		t.Fatalf("paste helper env = %q, want injected PATH", env)
	}
}
