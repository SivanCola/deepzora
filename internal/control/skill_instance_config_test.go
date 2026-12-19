package control

import (
	"os"
	"path/filepath"
	"testing"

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
