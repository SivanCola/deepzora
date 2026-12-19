package config

import (
	"strings"
	"testing"
)

func TestSetExpansionLookupScopesPluginAndSkillExpansion(t *testing.T) {
	t.Setenv("WP04_EXPAND_TOKEN", "host-sentinel")
	cfg := Default()
	cfg.Plugins = []PluginEntry{{
		Name:    "svc",
		Type:    "http",
		URL:     "https://example.invalid/${WP04_EXPAND_TOKEN}",
		Headers: map[string]string{"Authorization": "Bearer ${WP04_EXPAND_TOKEN}"},
	}}
	cfg.Skills.Paths = []string{"/skills/${WP04_EXPAND_TOKEN}"}
	cfg.SetExpansionLookup(func(name string) string {
		if name == "WP04_EXPAND_TOKEN" {
			return "injected-token"
		}
		return ""
	})
	expanded := cfg.Plugins[0].ExpandedPlugin()
	if strings.Contains(expanded.URL, "host-sentinel") || !strings.Contains(expanded.URL, "injected-token") {
		t.Fatalf("expanded plugin URL = %q, want injected token", expanded.URL)
	}
	if got := expanded.Headers["Authorization"]; got != "Bearer injected-token" {
		t.Fatalf("expanded plugin header = %q", got)
	}
	paths := cfg.SkillCustomPaths()
	if len(paths) != 1 || !strings.Contains(paths[0], "injected-token") || strings.Contains(paths[0], "host-sentinel") {
		t.Fatalf("skill custom paths = %v, want injected token", paths)
	}
	legacy := Default()
	legacy.Plugins = []PluginEntry{{Name: "svc", Type: "http", URL: "https://example.invalid/${WP04_EXPAND_TOKEN}"}}
	if got := legacy.Plugins[0].ExpandedPlugin().URL; !strings.Contains(got, "host-sentinel") {
		t.Fatalf("legacy expansion did not read process env: %q", got)
	}
}
