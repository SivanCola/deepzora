//go:build !windows

package cli

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestStartMCPOpenCommandReapsExitedChild(t *testing.T) {
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := startMCPOpenCommand(cmd); err != nil {
		t.Fatalf("startMCPOpenCommand: %v", err)
	}
	pid := cmd.Process.Pid
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("launcher child %d remained after exit (kill err=%v)", pid, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
