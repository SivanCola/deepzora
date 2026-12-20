//go:build !windows

package service

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestUnixTerminalProcessPTYSmoke(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("sh is unavailable: %v", err)
	}
	proc, err := startTerminalProcess(terminalStartSpec{
		command: commandForShellPath(shell, "sh"),
		dir:     t.TempDir(),
		env:     terminalEnvironment([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}),
		cols:    defaultTerminalColumns,
		rows:    defaultTerminalRows,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Close()

	if err := proc.Resize(100, 30); err != nil {
		t.Fatalf("resize PTY: %v", err)
	}

	const marker = "deepzora-pty-smoke"
	readResult := make(chan error, 1)
	markerSeen := make(chan struct{})
	go func() {
		var output bytes.Buffer
		buf := make([]byte, 4096)
		seen := false
		for {
			n, readErr := proc.Read(buf)
			if n > 0 {
				output.Write(buf[:n])
				if !seen && bytes.Contains(output.Bytes(), []byte(marker)) {
					seen = true
					close(markerSeen)
				}
			}
			if readErr != nil {
				if !seen {
					readResult <- readErr
				} else {
					readResult <- nil
				}
				return
			}
		}
	}()

	if _, err := proc.Write([]byte("printf '" + marker + "\\n'\n")); err != nil {
		t.Fatalf("write PTY command: %v", err)
	}
	select {
	case <-markerSeen:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for PTY output")
	}

	if _, err := proc.Write([]byte("exit\n")); err != nil {
		t.Fatalf("write PTY exit: %v", err)
	}
	waitResult := make(chan error, 1)
	go func() {
		_, waitErr := proc.Wait()
		waitResult <- waitErr
	}()
	select {
	case err := <-waitResult:
		if err != nil {
			t.Fatalf("wait for PTY exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for PTY process exit")
	}
	select {
	case err := <-readResult:
		if err != nil {
			t.Fatalf("read PTY output: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for PTY reader to finish")
	}
}

func TestConcurrentTerminalProcessesIsolateEnvAndExitCleanly(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("sh is unavailable: %v", err)
	}
	t.Setenv("DEEPZORA_TEST_INSTANCE", "HOST_SENTINEL_SHOULD_NOT_LEAK")
	type fixture struct {
		proc     terminalProcess
		marker   string
		home     string
		output   string
		pid      int
		childPID int
	}
	script := `printf 'READY %s %s %s\n' "$$" "$HOME" "${DEEPZORA_TEST_INSTANCE-unset}"
sleep 60 &
child=$!
printf 'CHILD %s\n' "$child"
wait`
	markers := []string{"INSTANCE_ALPHA", "INSTANCE_BETA"}
	started := make(chan fixture, len(markers))
	startErrs := make(chan error, len(markers))
	var startWG sync.WaitGroup
	for _, marker := range markers {
		startWG.Add(1)
		go func(marker string) {
			defer startWG.Done()
			home := t.TempDir()
			proc, startErr := startTerminalProcess(terminalStartSpec{
				command: terminalCommand{path: shell, args: []string{"-c", script}, label: "sh"},
				dir:     home,
				env: terminalEnvironment([]string{
					"PATH=" + os.Getenv("PATH"),
					"HOME=" + home,
					"DEEPZORA_TEST_INSTANCE=" + marker,
				}),
				cols: defaultTerminalColumns,
				rows: defaultTerminalRows,
			})
			if startErr != nil {
				startErrs <- startErr
				return
			}
			started <- fixture{proc: proc, marker: marker, home: home}
		}(marker)
	}
	startWG.Wait()
	close(started)
	close(startErrs)
	for startErr := range startErrs {
		t.Fatalf("start terminal process: %v", startErr)
	}
	fixtures := make([]fixture, 0, len(markers))
	for f := range started {
		fixtures = append(fixtures, f)
	}
	if len(fixtures) != len(markers) {
		t.Fatalf("started %d terminal processes, want %d", len(fixtures), len(markers))
	}
	for i := range fixtures {
		f := &fixtures[i]
		readCh := make(chan string, 1)
		go func(proc terminalProcess) {
			var out bytes.Buffer
			buf := make([]byte, 512)
			for !strings.Contains(out.String(), "CHILD ") {
				n, readErr := proc.Read(buf)
				if n > 0 {
					out.Write(buf[:n])
				}
				if readErr != nil {
					break
				}
			}
			readCh <- out.String()
		}(f.proc)
		select {
		case f.output = <-readCh:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s timed out waiting for PTY output", f.marker)
		}
		fields := strings.Fields(strings.TrimSpace(f.output))
		if len(fields) < 4 || fields[0] != "READY" {
			t.Fatalf("%s unexpected output: %q", f.marker, f.output)
		}
		f.pid, err = strconv.Atoi(fields[1])
		if err != nil {
			t.Fatalf("%s pid parse: %v (%q)", f.marker, err, f.output)
		}
		if fields[2] != f.home || fields[3] != f.marker {
			t.Fatalf("%s env leaked: home=%q marker=%q output=%q", f.marker, fields[2], fields[3], f.output)
		}
		childPID := 0
		for _, line := range strings.Split(f.output, "\n") {
			if strings.HasPrefix(line, "CHILD ") {
				childPID, err = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "CHILD ")))
				if err != nil {
					t.Fatalf("%s child pid parse: %v (%q)", f.marker, err, line)
				}
			}
		}
		if childPID <= 0 {
			t.Fatalf("%s child pid missing: %q", f.marker, f.output)
		}
		f.childPID = childPID
		raw, ok := f.proc.(*unixTerminalProcess)
		if !ok || raw.cmd.Process == nil {
			t.Fatalf("%s returned %T without an OS process", f.marker, f.proc)
		}
		if raw.cmd.Process.Pid != f.pid {
			t.Fatalf("%s OS pid %d != shell pid %d", f.marker, raw.cmd.Process.Pid, f.pid)
		}
	}
	if fixtures[0].pid == fixtures[1].pid {
		t.Fatalf("terminal processes shared pid %d", fixtures[0].pid)
	}
	if fixtures[0].home == fixtures[1].home {
		t.Fatalf("terminal processes shared home %q", fixtures[0].home)
	}
	for i := range fixtures {
		other := fixtures[1-i]
		f := fixtures[i]
		if strings.Contains(f.output, other.marker) || strings.Contains(f.output, other.home) {
			t.Fatalf("%s observed sibling env: %q", f.marker, f.output)
		}
		if strings.Contains(f.output, "HOST_SENTINEL_SHOULD_NOT_LEAK") {
			t.Fatalf("%s inherited host sentinel: %q", f.marker, f.output)
		}
	}

	closed := make(chan struct{})
	var closeWG sync.WaitGroup
	for i := range fixtures {
		f := fixtures[i]
		closeWG.Add(1)
		go func() {
			defer closeWG.Done()
			_ = f.proc.Close()
			_, _ = f.proc.Wait()
		}()
	}
	go func() {
		closeWG.Wait()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out closing concurrent terminal processes")
	}
	waitGone := func(pid int, label string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			killErr := syscall.Kill(pid, 0)
			if errors.Is(killErr, syscall.ESRCH) {
				return
			}
			if killErr != nil && !errors.Is(killErr, syscall.EPERM) {
				t.Fatalf("%s pid %d probe: %v", label, pid, killErr)
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s pid %d still alive after Close", label, pid)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	for i := range fixtures {
		f := fixtures[i]
		if f.childPID == fixtures[1-i].childPID || f.childPID == f.pid {
			t.Fatalf("%s child pid %d is not distinct", f.marker, f.childPID)
		}
		waitGone(f.pid, f.marker+" shell")
		waitGone(f.childPID, f.marker+" child")
	}
}
