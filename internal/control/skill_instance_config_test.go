package control

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/skill"
)

func TestSkillPreferencesUseInstanceConfigWithoutEnvMutation(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	globalCfg := config.Default()
	if err := globalCfg.SetSkillEnabled("global-skill", false); err != nil {
		t.Fatal(err)
	}
	if err := globalCfg.SaveTo(config.UserConfigPath()); err != nil {
		t.Fatal(err)
	}
	paths := config.NewInstancePaths(t.TempDir())
	configDir := t.TempDir()
	paths.ConfigPath = filepath.Join(configDir, "instance.toml")
	instanceCfg := config.Default()
	if err := instanceCfg.SetSkillEnabled("instance-skill", false); err != nil {
		t.Fatal(err)
	}
	if err := instanceCfg.SaveTo(paths.ConfigPath); err != nil {
		t.Fatal(err)
	}
	const envKey = "WP04_INSTANCE_SKILL_CREDENTIAL_SENTINEL"
	if err := os.WriteFile(filepath.Join(configDir, ".env"), []byte(envKey+"=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctrl := New(Options{
		Paths:  paths,
		Sink:   event.Discard,
		Skills: []skill.Skill{{Name: "instance-skill"}, {Name: "global-skill"}},
	})
	defer ctrl.Close()
	if ctrl.SkillEnabled("instance-skill") {
		t.Fatal("instance-disabled skill reported enabled; global config was likely read")
	}
	if !ctrl.SkillEnabled("global-skill") {
		t.Fatal("global-disabled skill affected the instance configuration")
	}
	disabled := ctrl.DisabledSkills()
	if len(disabled) != 1 || disabled[0].Name != "instance-skill" {
		t.Fatalf("DisabledSkills = %+v, want only instance-skill", disabled)
	}
	if err := ctrl.SetSkillEnabled("instance-skill", true); err != nil {
		t.Fatal(err)
	}
	if value, ok := os.LookupEnv(envKey); ok {
		t.Fatalf("SetSkillEnabled loaded instance .env into process environment: %q", value)
	}
	reloaded := config.LoadForEditWithoutCredentials(paths.ConfigPath)
	if reloaded.IsSkillDisabled("instance-skill") {
		t.Fatal("instance config was not updated by SetSkillEnabled")
	}
	if !globalCfg.IsSkillDisabled("global-skill") {
		t.Fatal("global sentinel config changed")
	}
}

func TestSetSkillEnabledInstanceLockDoesNotUseGlobalConfigLock(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	paths := config.NewInstancePaths(t.TempDir())
	paths.ConfigPath = filepath.Join(t.TempDir(), "instance.toml")
	instanceCfg := config.Default()
	if err := instanceCfg.SaveTo(paths.ConfigPath); err != nil {
		t.Fatal(err)
	}
	ctrl := New(Options{
		Paths:  paths,
		Sink:   event.Discard,
		Skills: []skill.Skill{{Name: "instance-skill"}},
	})
	defer ctrl.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestSetSkillEnabledGlobalConfigLockHelperProcess$")
	cmd.Env = append(os.Environ(), "GO_WANT_SKILL_LOCK_HELPER=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "locked" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("global config lock helper did not lock: line=%q err=%v", line, err)
	}

	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- ctrl.SetSkillEnabled("instance-skill", false) }()
	select {
	case err := <-done:
		if err != nil {
			_ = stdin.Close()
			_ = cmd.Wait()
			t.Fatalf("SetSkillEnabled failed: %v", err)
		}
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			_ = stdin.Close()
			_ = cmd.Wait()
			t.Fatalf("SetSkillEnabled waited on the global user-config edit lock (%v)", elapsed)
		}
	case <-time.After(2 * time.Second):
		_ = stdin.Close()
		select {
		case <-done:
		case <-time.After(6 * time.Second):
		}
		_ = cmd.Wait()
		t.Fatal("SetSkillEnabled blocked on the global user-config edit lock")
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("global config lock helper failed: %v", err)
	}
	reloaded, err := config.LoadForEditWithoutCredentialsReadOnlyStrict(paths.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.IsSkillDisabled("instance-skill") {
		t.Fatal("instance config was not updated while the global config lock was held")
	}
}

func TestSetSkillEnabledGlobalConfigLockHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_SKILL_LOCK_HELPER") != "1" {
		t.Skip("helper process")
	}
	unlock, err := config.LockConfigFileEdits(config.UserConfigPath())
	if err != nil {
		t.Fatalf("lock global config: %v", err)
	}
	defer unlock()
	if _, err := os.Stdout.WriteString("locked\n"); err != nil {
		t.Fatal(err)
	}
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}
