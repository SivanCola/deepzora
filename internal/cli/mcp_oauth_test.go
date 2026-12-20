package cli

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/plugin"
)

func TestMCPAuthCLIUsesDeepzoraPrivateState(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	t.Chdir(workspace)
	entry := config.PluginEntry{Name: "figma", Type: "http", URL: "https://mcp.figma.com/mcp", Source: config.MCPSourceUserConfig}
	if _, err := config.InstallUserPluginForRoot(workspace, entry, true); err != nil {
		t.Fatal(err)
	}

	previous := mcpAuthorizeForCLI
	mcpAuthorizeForCLI = func(_ context.Context, spec plugin.Spec, openURL func(string) error) error {
		if spec.Name != "figma" || spec.URL != entry.URL {
			t.Fatalf("authorization spec = %+v", spec)
		}
		if spec.StateDir == "" || strings.HasPrefix(filepath.Clean(spec.StateDir), filepath.Clean(workspace)+string(filepath.Separator)) {
			t.Fatalf("OAuth state dir must be private Deepzora state, got %q", spec.StateDir)
		}
		if spec.OAuthHTTPClient == nil || openURL == nil {
			t.Fatal("authorization requires the proxy-aware client and browser opener")
		}
		return nil
	}
	t.Cleanup(func() { mcpAuthorizeForCLI = previous })
	if code := mcpAuthCLI([]string{"figma"}); code != 0 {
		t.Fatalf("mcp auth exit = %d", code)
	}
}

func TestOpenMCPAuthorizationURLValidatesAndStarts(t *testing.T) {
	previous := mcpAuthBrowserOpen
	var opened []string
	mcpAuthBrowserOpen = func(target string) error {
		opened = append(opened, target)
		return nil
	}
	t.Cleanup(func() { mcpAuthBrowserOpen = previous })

	if err := openMCPAuthorizationURL("https://auth.example.test/authorize?x=1"); err != nil {
		t.Fatalf("openMCPAuthorizationURL: %v", err)
	}
	if len(opened) != 1 || opened[0] != "https://auth.example.test/authorize?x=1" {
		t.Fatalf("opened URLs = %#v", opened)
	}
	for _, raw := range []string{"", "javascript:alert(1)", "file:///etc/passwd", "https://user:pass@example.test/authorize", "http:///missing-host"} {
		if err := openMCPAuthorizationURL(raw); err == nil {
			t.Errorf("authorization URL %q was accepted", raw)
		}
	}
	if len(opened) != 1 {
		t.Fatalf("unsafe URLs reached the browser opener %d times", len(opened)-1)
	}
	mcpAuthBrowserOpen = func(string) error { return errors.New("no launcher") }
	if err := openMCPAuthorizationURL("https://auth.example.test/authorize"); err == nil || !strings.Contains(err.Error(), "no launcher") {
		t.Fatalf("launcher failure = %v", err)
	}
}

func TestMCPAuthCLIRejectsIneligibleConfigurations(t *testing.T) {
	tests := []struct {
		name  string
		entry config.PluginEntry
	}{
		{name: "stdio", entry: config.PluginEntry{Name: "server", Type: "stdio", Command: "server-mcp"}},
		{name: "legacy SSE", entry: config.PluginEntry{Name: "server", Type: "sse", URL: "https://mcp.example.test/sse"}},
		{name: "static authentication", entry: config.PluginEntry{
			Name: "server", Type: "http", URL: "https://mcp.example.test/mcp",
			Headers: map[string]string{"Authorization": "Bearer configured"},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			isolateCLIConfigHome(t)
			workspace := t.TempDir()
			t.Chdir(workspace)
			tc.entry.Source = config.MCPSourceUserConfig
			_, installErr := config.InstallUserPluginForRoot(workspace, tc.entry, true)
			if tc.entry.Type == "sse" {
				if installErr == nil {
					t.Fatal("retired transport was installed")
				}
				return
			}
			if err := installErr; err != nil {
				t.Fatal(err)
			}

			called := false
			previous := mcpAuthorizeForCLI
			mcpAuthorizeForCLI = func(context.Context, plugin.Spec, func(string) error) error {
				called = true
				return nil
			}
			t.Cleanup(func() { mcpAuthorizeForCLI = previous })
			if code := mcpAuthCLI([]string{"server"}); code == 0 {
				t.Fatal("mcp auth unexpectedly accepted an ineligible server")
			}
			if called {
				t.Fatal("ineligible server reached the OAuth implementation")
			}
		})
	}
}
