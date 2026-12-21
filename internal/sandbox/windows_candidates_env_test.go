package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWindowsShellCandidatesUseInjectedEnvironment(t *testing.T) {
	hostRoot := t.TempDir()
	for _, key := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)", "LOCALAPPDATA", "SystemRoot", "ProgramData", "USERPROFILE"} {
		t.Setenv(key, filepath.Join(hostRoot, key))
	}
	instanceRoot := t.TempDir()
	instancePF := filepath.Join(instanceRoot, "ProgramFiles")
	instanceLA := filepath.Join(instanceRoot, "LocalAppData")
	instanceWin := filepath.Join(instanceRoot, "Windows")
	instancePD := filepath.Join(instanceRoot, "ProgramData")
	instanceUP := filepath.Join(instanceRoot, "UserProfile")
	env := []string{
		"ProgramFiles=" + instancePF,
		"LOCALAPPDATA=" + instanceLA,
		"SystemRoot=" + instanceWin,
		"ProgramData=" + instancePD,
		"USERPROFILE=" + instanceUP,
	}
	injected := func() []string { return env }

	powerShell := strings.Join(windowsPowerShellCandidatesWithEnv(injected), "\n")
	for _, want := range []string{
		filepath.Join(instancePF, "PowerShell", "7", "pwsh.exe"),
		filepath.Join(instanceLA, "Microsoft", "WindowsApps", "pwsh.exe"),
		filepath.Join(instanceWin, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
	} {
		if !strings.Contains(powerShell, want) {
			t.Fatalf("PowerShell candidates missing %q: %s", want, powerShell)
		}
	}
	if strings.Contains(powerShell, hostRoot) {
		t.Fatalf("PowerShell candidates read host environment: %s", powerShell)
	}

	gitRoots := strings.Join(windowsStandardGitRootsWithEnv(injected), "\n")
	for _, want := range []string{
		filepath.Join(instancePF, "Git"),
		filepath.Join(instanceLA, "Programs", "Git"),
		filepath.Join(instancePD, "chocolatey", "lib", "git", "tools"),
		filepath.Join(instanceUP, "scoop", "apps", "git", "current"),
	} {
		if !strings.Contains(gitRoots, want) {
			t.Fatalf("Git roots missing %q: %s", want, gitRoots)
		}
	}
	if strings.Contains(gitRoots, hostRoot) {
		t.Fatalf("Git roots read host environment: %s", gitRoots)
	}
}

func TestShellLookPathUsesInjectedPath(t *testing.T) {
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, "bash"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", hostDir)
	t.Setenv("PATHEXT", ".exe")

	instanceDir := t.TempDir()
	for _, name := range []string{"bash", "pwsh.exe"} {
		if err := os.WriteFile(filepath.Join(instanceDir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	injected := func() []string {
		return []string{"PATH=" + instanceDir, "PATHEXT=.exe"}
	}
	got, err := lookPathInProcessEnv("windows", "pwsh", injected)
	if err != nil || got != filepath.Join(instanceDir, "pwsh.exe") {
		t.Fatalf("windows lookPath = (%q, %v), want injected pwsh.exe", got, err)
	}
	if runtime.GOOS != "windows" {
		got, err = lookPathInProcessEnv("linux", "bash", injected)
		if err != nil || got != filepath.Join(instanceDir, "bash") {
			t.Fatalf("linux lookPath = (%q, %v), want injected bash", got, err)
		}
	}
	if _, err := lookPathInProcessEnv("linux", "bash", func() []string { return nil }); err == nil {
		t.Fatal("empty injected PATH fell back to host PATH")
	}
}

func TestWindowsWSLClassificationUsesInjectedEnvironment(t *testing.T) {
	hostWin := filepath.Join(t.TempDir(), "HostWindows")
	t.Setenv("SystemRoot", hostWin)
	t.Setenv("windir", hostWin)
	instanceWin := filepath.Join(t.TempDir(), "InstanceWindows")
	injected := func() []string { return []string{"SystemRoot=" + instanceWin} }
	hostWSL := filepath.Join(hostWin, "System32", "bash.exe")
	if isWindowsWSLBashWithEnv(hostWSL, "windows", injected) {
		t.Fatalf("injected env classification read host SystemRoot for %q", hostWSL)
	}
	instanceWSL := filepath.Join(instanceWin, "System32", "bash.exe")
	if !isWindowsWSLBashWithEnv(instanceWSL, "windows", injected) {
		t.Fatalf("injected SystemRoot did not classify %q as WSL launcher", instanceWSL)
	}
	if !isWindowsWSLBashWithEnv(`C:\Users\u\AppData\Local\Microsoft\WindowsApps\bash.exe`, "windows", func() []string { return nil }) {
		t.Fatal("WindowsApps bash alias was not excluded")
	}
}
