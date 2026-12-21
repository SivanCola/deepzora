//go:build !windows

package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestConcurrentLauncherResolutionsUseInstanceBaseEnvAndReap audits the WP-04
// auxiliary-process boundary for npm launcher resolution: two independent Spec
// instances resolve at the same time through distinct fake npm executables,
// overlap on a start barrier, keep their instance BaseEnv isolated from the
// host and sibling instance, and leave no live child processes behind.
func TestConcurrentLauncherResolutionsUseInstanceBaseEnvAndReap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t.Setenv("DEEPZORA_LAUNCHER_HOST_SENTINEL", "host-only-secret")

	type fixture struct {
		name    string
		token   string
		binDir  string
		home    string
		envFile string
		pidFile string
		started string
		sibling string
		spec    Spec
	}
	fixtures := make([]fixture, 2)
	for i, name := range []string{"alpha", "beta"} {
		dir := t.TempDir()
		binDir := filepath.Join(dir, "bin")
		home := filepath.Join(dir, "home")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		script := `#!/bin/sh
printf '%s\n' "$$" > "$PID_FILE"
: > "$STARTED_FILE"
i=0
while [ ! -f "$SIBLING_STARTED" ] && [ "$i" -lt 300 ]; do
  i=$((i+1))
  sleep 0.01
done
env | sort > "$ENV_FILE"
printf '{"version":"1.2.3","dist":{"integrity":"sha512-%s"}}\n' "$INSTANCE_MARKER"
`
		if err := os.WriteFile(filepath.Join(binDir, "npm"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		fixtures[i] = fixture{
			name:    name,
			token:   name + "-instance-env",
			binDir:  binDir,
			home:    home,
			envFile: filepath.Join(dir, "env.txt"),
			pidFile: filepath.Join(dir, "pid"),
			started: filepath.Join(dir, "started"),
		}
	}
	for i := range fixtures {
		fixtures[i].sibling = fixtures[1-i].started
		fixtures[i].spec = Spec{
			Name:    fixtures[i].name,
			Command: "npx",
			Args:    []string{"-y", "fixture-pkg"},
			BaseEnv: []string{
				"PATH=" + fixtures[i].binDir + ":/usr/bin:/bin",
				"SHELL=/bin/sh",
				"HOME=" + fixtures[i].home,
				"INSTANCE_MARKER=" + fixtures[i].token,
				"ENV_FILE=" + fixtures[i].envFile,
				"PID_FILE=" + fixtures[i].pidFile,
				"STARTED_FILE=" + fixtures[i].started,
				"SIBLING_STARTED=" + fixtures[i].sibling,
			},
		}
	}

	type result struct {
		version string
		digest  string
		err     error
	}
	results := make([]result, len(fixtures))
	var wg sync.WaitGroup
	for i := range fixtures {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			version, digest, err := resolveNPMPackage(ctx, fixtures[idx].spec, "fixture-pkg")
			results[idx] = result{version: version, digest: digest, err: err}
		}(i)
	}
	wg.Wait()

	pids := make([]int, len(fixtures))
	for i, res := range results {
		fx := fixtures[i]
		if res.err != nil {
			t.Fatalf("%s resolve: %v", fx.name, res.err)
		}
		if res.version != "fixture-pkg@1.2.3" {
			t.Fatalf("%s resolved version = %q", fx.name, res.version)
		}
		if i > 0 && res.digest == results[0].digest {
			t.Fatalf("%s and %s share digest %q", fixtures[0].name, fx.name, res.digest)
		}
		if _, err := os.Stat(fx.started); err != nil {
			t.Fatalf("%s did not reach the overlap barrier: %v", fx.name, err)
		}
		body, err := os.ReadFile(fx.envFile)
		if err != nil {
			t.Fatalf("%s env file: %v", fx.name, err)
		}
		env := string(body)
		if !strings.Contains(env, "INSTANCE_MARKER="+fx.token+"\n") {
			t.Fatalf("%s missing own instance marker: %s", fx.name, env)
		}
		other := fixtures[1-i]
		if strings.Contains(env, other.token) {
			t.Fatalf("%s leaked sibling instance value %q", fx.name, other.token)
		}
		if strings.Contains(env, "DEEPZORA_LAUNCHER_HOST_SENTINEL") || strings.Contains(env, "host-only-secret") {
			t.Fatalf("%s leaked host sentinel: %s", fx.name, env)
		}
		if !strings.Contains(env, "HOME="+fx.home+"\n") {
			t.Fatalf("%s missing own HOME=%s in instance env", fx.name, fx.home)
		}
		pidBody, err := os.ReadFile(fx.pidFile)
		if err != nil {
			t.Fatalf("%s pid file: %v", fx.name, err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(pidBody)))
		if err != nil || pid <= 0 {
			t.Fatalf("%s pid file = %q", fx.name, pidBody)
		}
		pids[i] = pid
		if i > 0 && pids[0] == pid {
			t.Fatalf("%s and %s share helper pid %d", fixtures[0].name, fx.name, pid)
		}
		if helperProcessAlive(pid) {
			t.Fatalf("%s helper pid %d was not reaped after resolve", fx.name, pid)
		}
	}
}

// TestConcurrentGitLauncherResolutionsUseInstanceBaseEnvAndReap audits the
// git ls-remote launcher-resolution branch with two concurrent fake git
// executables, proving instance BaseEnv isolation, distinct resolved commits,
// overlapping child execution, and reaping.
func TestConcurrentGitLauncherResolutionsUseInstanceBaseEnvAndReap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t.Setenv("DEEPZORA_GIT_LAUNCHER_HOST_SENTINEL", "host-only-secret")

	type fixture struct {
		name, token, commit string
		home, binDir        string
		envFile, pidFile    string
		started, sibling    string
		spec                Spec
	}
	commits := []string{strings.Repeat("1", 40), strings.Repeat("2", 40)}
	fixtures := make([]fixture, 2)
	for i, name := range []string{"alpha", "beta"} {
		dir := t.TempDir()
		binDir := filepath.Join(dir, "bin")
		home := filepath.Join(dir, "home")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		script := `#!/bin/sh
printf '%s\n' "$$" > "$PID_FILE"
: > "$STARTED_FILE"
i=0
while [ ! -f "$SIBLING_STARTED" ] && [ "$i" -lt 300 ]; do
  i=$((i+1))
  sleep 0.01
done
env | sort > "$ENV_FILE"
printf '%s\trefs/heads/main\n' "$INSTANCE_COMMIT"
`
		if err := os.WriteFile(filepath.Join(binDir, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(binDir, "noshell"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		fixtures[i] = fixture{
			name: name, token: name + "-git-env", commit: commits[i],
			home: home, binDir: binDir,
			envFile: filepath.Join(dir, "env.txt"),
			pidFile: filepath.Join(dir, "pid"),
			started: filepath.Join(dir, "started"),
		}
	}
	for i := range fixtures {
		fixtures[i].sibling = fixtures[1-i].started
		fixtures[i].spec = Spec{
			Name:    fixtures[i].name,
			Command: "npx",
			Args:    []string{"git+https://example.invalid/repo.git@main"},
			BaseEnv: []string{
				"PATH=" + fixtures[i].binDir + ":/usr/bin:/bin",
				"SHELL=" + filepath.Join(fixtures[i].binDir, "noshell"),
				"HOME=" + fixtures[i].home,
				"INSTANCE_MARKER=" + fixtures[i].token,
				"INSTANCE_COMMIT=" + fixtures[i].commit,
				"ENV_FILE=" + fixtures[i].envFile,
				"PID_FILE=" + fixtures[i].pidFile,
				"STARTED_FILE=" + fixtures[i].started,
				"SIBLING_STARTED=" + fixtures[i].sibling,
			},
		}
	}

	type result struct {
		commit string
		digest string
		err    error
	}
	results := make([]result, len(fixtures))
	var wg sync.WaitGroup
	for i := range fixtures {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			commit, digest, err := resolveGitLocator(ctx, fixtures[idx].spec, "git+https://example.invalid/repo.git@main")
			results[idx] = result{commit: commit, digest: digest, err: err}
		}(i)
	}
	wg.Wait()

	pids := make([]int, len(fixtures))
	for i, res := range results {
		fx := fixtures[i]
		if res.err != nil {
			t.Fatalf("%s resolve git launcher: %v", fx.name, res.err)
		}
		if res.commit != fx.commit {
			t.Fatalf("%s commit = %q, want %q", fx.name, res.commit, fx.commit)
		}
		if i > 0 && res.digest == results[0].digest {
			t.Fatalf("%s and %s share digest %q", fixtures[0].name, fx.name, res.digest)
		}
		if _, err := os.Stat(fx.started); err != nil {
			t.Fatalf("%s did not reach the overlap barrier: %v", fx.name, err)
		}
		body, err := os.ReadFile(fx.envFile)
		if err != nil {
			t.Fatalf("%s env file: %v", fx.name, err)
		}
		env := string(body)
		if !strings.Contains(env, "INSTANCE_MARKER="+fx.token+"\n") {
			t.Fatalf("%s missing own instance marker: %s", fx.name, env)
		}
		other := fixtures[1-i]
		if strings.Contains(env, other.token) {
			t.Fatalf("%s leaked sibling instance value %q", fx.name, other.token)
		}
		if strings.Contains(env, "DEEPZORA_GIT_LAUNCHER_HOST_SENTINEL") || strings.Contains(env, "host-only-secret") {
			t.Fatalf("%s leaked host sentinel: %s", fx.name, env)
		}
		if !strings.Contains(env, "HOME="+fx.home+"\n") {
			t.Fatalf("%s missing own HOME=%s in instance env", fx.name, fx.home)
		}
		pidBody, err := os.ReadFile(fx.pidFile)
		if err != nil {
			t.Fatalf("%s pid file: %v", fx.name, err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(pidBody)))
		if err != nil || pid <= 0 {
			t.Fatalf("%s pid file = %q", fx.name, pidBody)
		}
		pids[i] = pid
		if i > 0 && pids[0] == pid {
			t.Fatalf("%s and %s share helper pid %d", fixtures[0].name, fx.name, pid)
		}
		if helperProcessAlive(pid) {
			t.Fatalf("%s git helper pid %d was not reaped after resolve", fx.name, pid)
		}
	}
}
