package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func TestPasteHelpersUseInstanceEnv(t *testing.T) {
	t.Setenv("DEEPZORA_PASTE_SECRET_TOKEN", "inherit")
	old := newPasteCommand
	var captured *exec.Cmd
	newPasteCommand = func(name string, args ...string) *exec.Cmd {
		captured = exec.Command("/bin/sh", "-c", "printf paste-ok")
		return captured
	}
	t.Cleanup(func() { newPasteCommand = old })
	out, err := readTmuxBufferWithEnv(func() []string { return []string{"PATH=/usr/bin:/bin"} })
	if err != nil || out != "paste-ok" {
		t.Fatalf("readTmuxBufferWithEnv = %q, %v", out, err)
	}
	env := strings.Join(captured.Env, "\n")
	if strings.Contains(env, "DEEPZORA_PASTE_SECRET_TOKEN=") {
		t.Fatal("paste helper inherited credential-like variable from process env")
	}
	if !strings.Contains(env, "PATH=/usr/bin:/bin") {
		t.Fatalf("paste helper env = %q, want injected PATH", env)
	}
}
