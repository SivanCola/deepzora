package sandbox

import (
	"path/filepath"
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
