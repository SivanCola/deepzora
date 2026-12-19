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
	cfg.Sandbox.AllowWrite = []string{"/write/${WP04_EXPAND_TOKEN}"}
	cfg.Sandbox.ForbidRead = []string{"/read/${WP04_EXPAND_TOKEN}"}
	allow := cfg.AllowWriteRoots()
	if len(allow) != 1 || !strings.Contains(allow[0], "injected-token") || strings.Contains(allow[0], "host-sentinel") {
		t.Fatalf("sandbox allow_write = %v, want injected token", allow)
	}
	writable := cfg.writableRoots("/workspace")
	writableFound := false
	for _, root := range writable {
		if strings.Contains(root, "host-sentinel") {
			t.Fatalf("writableRoots leaked host token: %v", writable)
		}
		if strings.Contains(root, "injected-token") {
			writableFound = true
		}
	}
	if !writableFound {
		t.Fatalf("writableRoots = %v, want injected token root", writable)
	}
	cfg.Network.Proxy.Password = "${WP04_EXPAND_TOKEN}"
	if got := cfg.NetworkProxySpec().Password; got != "injected-token" {
		t.Fatalf("proxy password = %q, want injected token", got)
	}
	forbid := cfg.ForbidReadRootsForRoot("/workspace")
	if len(forbid) != 1 || !strings.Contains(forbid[0], "injected-token") || strings.Contains(forbid[0], "host-sentinel") {
		t.Fatalf("sandbox forbid_read = %v, want injected token", forbid)
	}
	legacy := Default()
	legacy.Plugins = []PluginEntry{{Name: "svc", Type: "http", URL: "https://example.invalid/${WP04_EXPAND_TOKEN}"}}
	if got := legacy.Plugins[0].ExpandedPlugin().URL; !strings.Contains(got, "host-sentinel") {
		t.Fatalf("legacy expansion did not read process env: %q", got)
	}
	legacy.Sandbox.AllowWrite = []string{"/write/${WP04_EXPAND_TOKEN}"}
	if got := legacy.AllowWriteRoots(); len(got) != 1 || !strings.Contains(got[0], "host-sentinel") {
		t.Fatalf("legacy sandbox expansion = %v, want process env token", got)
	}
	legacy.Network.Proxy.Password = "${WP04_EXPAND_TOKEN}"
	if got := legacy.NetworkProxySpec().Password; got != "host-sentinel" {
		t.Fatalf("legacy proxy password = %q, want process env token", got)
	}
}
