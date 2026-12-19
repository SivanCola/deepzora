package boot

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/extension"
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

func TestPartialInstanceBotChannelsFailClosed(t *testing.T) {
	for _, home := range []string{"", "   "} {
		if got := botChannelsDir(home); got != "" {
			t.Fatalf("botChannelsDir(%q) = %q, want empty", home, got)
		}
	}
	instance := t.TempDir()
	if got := botChannelsDir(instance); got != filepath.Join(instance, "bot-channels") {
		t.Fatalf("botChannelsDir(instance) = %q", got)
	}
}

func TestPartialInstanceHomeHelpersFailClosed(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	root := t.TempDir()
	rule := "Read(src/app.go)"

	persist := projectWriteAccessPersister(root, "", "")
	if err := persist([]string{t.TempDir()}, rule); err == nil {
		t.Fatal("projectWriteAccessPersister with empty instance home succeeded")
	}
	if _, err := os.Stat(filepath.Join(globalHome, "project-grants.json")); !os.IsNotExist(err) {
		t.Fatalf("partial instance wrote global project grants: %v", err)
	}
	result := rememberPermissionRuleAt(root, rule, "")
	if result.Saved || result.Err == nil {
		t.Fatalf("rememberPermissionRuleAt empty home = saved:%v err=%v, want fail-closed", result.Saved, result.Err)
	}
	if _, err := os.Stat(filepath.Join(globalHome, "project-grants.json")); !os.IsNotExist(err) {
		t.Fatalf("partial instance wrote global project grants: %v", err)
	}

	res := finalizeBuildResult(&BuildResult{}, false, "")
	if res.Plan != nil || res.Status != nil {
		t.Fatal("partial instance finalized a runtime plan from global state")
	}
	plan := planForPreflight(Options{Paths: &config.InstancePaths{}, RuntimeReload: RuntimeReload{Graph: &extension.DependencyGraph{}}}, 1)
	if plan != nil {
		t.Fatal("partial instance built a preflight plan from global state")
	}

	legacy := rememberPermissionRule(root, rule)
	if !legacy.Saved || legacy.Err != nil {
		t.Fatalf("legacy rememberPermissionRule = saved:%v err:%v", legacy.Saved, legacy.Err)
	}
}
