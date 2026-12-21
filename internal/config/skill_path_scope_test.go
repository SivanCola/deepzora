package config

import "testing"

func TestSkillPathMutationsUseInstanceExpansionLookup(t *testing.T) {
	t.Setenv("WP04_SKILL_HOST", "/host/skills")
	t.Setenv("HOME", "/sentinel-host-home")
	cfg := Default()
	cfg.SetExpansionLookup(func(name string) string {
		if name == "WP04_SKILL_HOST" {
			return "/instance/skills"
		}
		return ""
	})
	if err := cfg.AddSkillPath("${WP04_SKILL_HOST}"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.AddSkillPath("/instance/skills"); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Skills.Paths) != 1 {
		t.Fatalf("instance AddSkillPath did not dedupe via injected lookup: %v", cfg.Skills.Paths)
	}
	if got := cfg.canonicalSkillPath("~/skills"); got != "" {
		t.Fatalf("instance canonical skill path expanded host home: %q", got)
	}
	if err := cfg.ExcludeSkillPath("${WP04_SKILL_HOST}"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.AddSkillPath("/instance/skills"); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Skills.ExcludedPaths) != 0 {
		t.Fatalf("instance AddSkillPath did not clear matching excluded path: %v", cfg.Skills.ExcludedPaths)
	}
	if ok, err := cfg.RemoveSkillPath("/instance/skills"); err != nil || !ok {
		t.Fatalf("instance RemoveSkillPath = %v, %v", ok, err)
	}
}
