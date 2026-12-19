package memory

import "testing"

func TestLoadInstanceLookupEnvOverridesProcessExperimentSwitch(t *testing.T) {
	t.Setenv("DEEPZORA_EXPERIMENT_NO_MEMORY", "1")
	set := Load(Options{UserDir: t.TempDir(), CWD: t.TempDir(), LookupEnv: func(string) string { return "" }})
	if set.Store.Dir == "" {
		t.Fatal("injected LookupEnv still honored process experiment kill-switch")
	}
	legacy := Load(Options{UserDir: t.TempDir(), CWD: t.TempDir()})
	if legacy.Store.Dir != "" {
		t.Fatal("legacy Load did not honor process experiment kill-switch")
	}
}
