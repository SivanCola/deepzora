package boot

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestPartialInstancePathsDoNotFallBackToGlobal(t *testing.T) {
	t.Setenv("DEEPZORA_HOME", t.TempDir())
	partial := Options{Paths: &config.InstancePaths{}}
	checks := map[string]string{
		"homeDir":          partial.homeDir(),
		"stateDir":         partial.stateDir(),
		"cacheDir":         partial.cacheDir(),
		"sessionDir":       partial.sessionDir(),
		"statsDir":         partial.statsDir(),
		"memoryDir":        partial.memoryDir(),
		"archiveDir":       partial.archiveDir(),
		"credentialsPath":  partial.credentialsPath(),
		"userConfigPath":   partial.userConfigPath(),
		"missingWarnState": partial.missingReasoningWarnStateDir(),
	}
	for name, value := range checks {
		if value != "" {
			t.Fatalf("partial instance %s = %q, want empty instead of global fallback", name, value)
		}
	}
	if paths := partial.managedConfigPaths(); len(paths) != 0 {
		t.Fatalf("partial instance managedConfigPaths = %v, want empty", paths)
	}
	legacy := Options{}
	if legacy.homeDir() == "" || legacy.cacheDir() == "" || legacy.userConfigPath() == "" {
		t.Fatal("legacy Options without Paths lost global fallback")
	}
}
