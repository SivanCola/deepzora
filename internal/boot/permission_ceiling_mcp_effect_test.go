package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/plugin"
)

// TestEffectToolCeilingGatesMCPConnectionsAndCatalog runs the real Boot stack
// with both a host-session MCP server and an auto-started user-configured
// server. When the application ToolCeiling excludes both servers, neither is
// contacted (no initialize/list/tools call) and use_capability refuses them;
// widening the ceiling to mcp:* lets both connect and answer through the same
// probe path, proving the zero-contact result is an admission effect rather
// than an unreachable stub.
func TestEffectToolCeilingGatesMCPConnectionsAndCatalog(t *testing.T) {
	isolateConfigHome(t)
	dir := robustTempDir(t)
	t.Chdir(dir)

	hostSrv, hostHits := countingMCPStub(t, "acp-extra")
	userSrv, userHits := countingMCPStub(t, "user-ceiling")
	userConfig := config.UserConfigPath()
	if err := os.MkdirAll(filepath.Dir(userConfig), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userConfig, []byte("[[plugins]]\nname = \"user-ceiling\"\ntype = \"http\"\nurl = \""+userSrv.URL+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "deepzora.toml", mcpCapabilityTestProviderConfig)
	approveWorkspace(t, dir)

	extra := []plugin.Spec{{
		Name:       "acp-extra",
		Type:       "http",
		URL:        hostSrv.URL,
		Authorized: true,
	}}
	ids := []string{
		"mcp-server:acp-extra",
		"mcp-tool:acp-extra/ping",
		"mcp-server:user-ceiling",
		"mcp-tool:user-ceiling/ping",
	}

	denied := runUseCapabilityCalls(t, Options{
		Sink:         event.Discard,
		ExtraPlugins: extra,
		ToolCeiling:  []string{"read_file", "use_capability"},
	}, ids...)
	time.Sleep(500 * time.Millisecond)
	if hostHits.Load() != 0 || userHits.Load() != 0 {
		t.Fatalf("ceiling-excluded MCP servers were contacted: host=%d user=%d\noutput=%s", hostHits.Load(), userHits.Load(), denied)
	}
	if strings.Contains(denied, "pong:") {
		t.Fatalf("ceiling-excluded MCP tool executed:\n%s", denied)
	}

	allowed := runUseCapabilityCalls(t, Options{
		Sink:         event.Discard,
		ExtraPlugins: extra,
		ToolCeiling:  []string{"use_capability", "mcp:*"},
	}, ids...)
	if hostHits.Load() == 0 || userHits.Load() == 0 {
		t.Fatalf("allowed MCP servers were not contacted: host=%d user=%d\noutput=%s", hostHits.Load(), userHits.Load(), allowed)
	}
	for _, want := range []string{"pong:acp-extra", "pong:user-ceiling"} {
		if !strings.Contains(allowed, want) {
			t.Fatalf("allowed MCP capability %q missing from output:\n%s", want, allowed)
		}
	}
}
