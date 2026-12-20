package installsource

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestPluginPlanFlagsReauthorizationWhenTierRises(t *testing.T) {
	src := t.TempDir()
	writeRuntimePlugin(t, src)
	project := t.TempDir()
	home := t.TempDir()
	tl := NewTool(Options{ProjectRoot: project, HomeDir: home})

	apply := execInstall(t, tl, map[string]any{
		"source": src,
		"kind":   "plugin",
		"apply":  true,
	})
	if !apply.OK || len(apply.Actions) != 1 {
		t.Fatalf("apply response = %+v", apply)
	}
	stateHome := filepath.Join(home, ".deepzora")
	st, err := pluginpkg.LoadState(stateHome)
	if err != nil || len(st.Plugins) != 1 {
		t.Fatalf("installed state = %+v, %v", st.Plugins, err)
	}
	st.Plugins[0].AuthorizedTier = "basic"
	if err := pluginpkg.SaveState(stateHome, st); err != nil {
		t.Fatal(err)
	}

	plan := execInstall(t, tl, map[string]any{
		"source": src,
		"kind":   "plugin",
		"apply":  false,
	})
	if !plan.OK || len(plan.Actions) != 1 {
		t.Fatalf("plan response = %+v", plan)
	}
	act := plan.Actions[0]
	if act.PermissionTier != "full_trust" {
		t.Fatalf("PermissionTier = %q, want full_trust", act.PermissionTier)
	}
	reasons := strings.Join(act.RiskReasons, "\n")
	if act.RiskLevel != RiskHigh || !strings.Contains(reasons, "does not cover permission tier") || !strings.Contains(reasons, "re-authorizes the plugin") {
		t.Fatalf("RiskLevel/RiskReasons = %q %v, want re-authorization warning", act.RiskLevel, act.RiskReasons)
	}
}
