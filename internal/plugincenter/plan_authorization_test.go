package plugincenter

import (
	"context"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestPlanExposesPermissionTierAndReapprovalWarning(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	v1 := makeArtifact(t, priv, "official/mod", "mod", "1.0.0")
	_, _ = installArtifact(t, center, staticRepo(v1), InstallRequest{ID: v1.desc.ID})

	st, err := pluginpkg.LoadState(center.home)
	if err != nil || len(st.Plugins) != 1 {
		t.Fatalf("installed plugin state = %+v, %v", st.Plugins, err)
	}
	if st.Plugins[0].AuthorizedTier != "full_trust" {
		t.Fatalf("initial AuthorizedTier = %q, want recorded full_trust", st.Plugins[0].AuthorizedTier)
	}
	st.Plugins[0].AuthorizedTier = "basic"
	if err := pluginpkg.SaveState(center.home, st); err != nil {
		t.Fatal(err)
	}

	v2 := makeArtifact(t, priv, "official/mod", "mod", "2.0.0")
	plan, err := center.Plan(context.Background(), staticRepo(v2), InstallRequest{ID: v2.desc.ID, Replace: true})
	if err != nil {
		t.Fatalf("update plan: %v", err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].PermissionTier != "full_trust" {
		t.Fatalf("plan action permission tier = %+v", plan.Actions)
	}
	warnings := strings.Join(plan.Warnings, "\n")
	if !strings.Contains(warnings, "does not cover permission tier") || !strings.Contains(warnings, "re-authorizes") {
		t.Fatalf("plan warnings missing re-authorization notice: %#v", plan.Warnings)
	}
	if _, err := center.Apply(context.Background(), staticRepo(v2), InstallRequest{ID: v2.desc.ID, Replace: true, PlanID: plan.PlanID}); err != nil {
		t.Fatalf("update apply: %v", err)
	}
	st, err = pluginpkg.LoadState(center.home)
	if err != nil || len(st.Plugins) != 1 || st.Plugins[0].AuthorizedTier != "full_trust" {
		t.Fatalf("approved state = %+v, %v", st.Plugins, err)
	}

	v3 := makeArtifact(t, priv, "official/mod", "mod", "3.0.0")
	plan, err = center.Plan(context.Background(), staticRepo(v3), InstallRequest{ID: v3.desc.ID, Replace: true})
	if err != nil {
		t.Fatalf("next plan: %v", err)
	}
	if strings.Contains(strings.Join(plan.Warnings, "\n"), "does not cover permission tier") {
		t.Fatalf("approved plugin still warns: %#v", plan.Warnings)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].PermissionTier != "full_trust" {
		t.Fatalf("next plan action = %+v", plan.Actions)
	}
}
