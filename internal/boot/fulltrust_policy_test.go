package boot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/extension"
	"github.com/SivanCola/deepzora/internal/extension/protocol"
	"github.com/SivanCola/deepzora/internal/extension/sidecar"
	"github.com/SivanCola/deepzora/internal/hook"
)

func TestDisableFullTrustPluginsBlocksLocalMCPAndKeepsRemote(t *testing.T) {
	isolateConfigHome(t)
	dir := robustTempDir(t)
	t.Chdir(dir)

	remote, _ := countingMCPStub(t, "remote-ok")
	marker := filepath.Join(dir, "local-started.marker")
	userConfig := config.UserConfigPath()
	if err := os.MkdirAll(filepath.Dir(userConfig), 0o700); err != nil {
		t.Fatal(err)
	}
	cfgText := fmt.Sprintf("[[plugins]]\nname = \"remote-ok\"\ntype = \"http\"\nurl = %q\n\n[[plugins]]\nname = \"localtest\"\ntype = \"stdio\"\ncommand = \"/bin/sh\"\nargs = [\"-c\", %q]\n",
		remote.URL, "echo started > "+marker)
	if err := os.WriteFile(userConfig, []byte(cfgText), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "deepzora.toml", mcpCapabilityTestProviderConfig)
	approveWorkspace(t, dir)

	output := runUseCapabilityCalls(t, Options{
		Sink:                    event.Discard,
		DisableFullTrustPlugins: true,
		ToolCeiling:             []string{"use_capability", "mcp:*"},
	}, "mcp-tool:remote-ok/ping", "mcp-tool:localtest/ping")
	time.Sleep(300 * time.Millisecond)
	if !strings.Contains(output, "pong:remote-ok") {
		t.Fatalf("remote HTTP MCP server was blocked by DisableFullTrustPlugins:\n%s", output)
	}
	if strings.Contains(output, "pong:localtest") {
		t.Fatalf("local stdio MCP server ran despite DisableFullTrustPlugins:\n%s", output)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("local stdio MCP process started despite DisableFullTrustPlugins (marker err=%v)", err)
	}
}

func TestDisableFullTrustPluginsSkipsInstalledRuntimeSidecars(t *testing.T) {
	opts, _ := moduleEffectSetup(t, "fulltrust-runtime")
	installProviderFake(t, opts.homeDir(), "denyruntime", nil)
	started := false
	opts.DisableFullTrustPlugins = true
	opts.startExtensionPackages = func(context.Context, string, protocol.SessionContext, sidecar.UIHandler, *sidecar.Manager, *extension.RuntimePlan) (*sidecar.Manager, []string, error) {
		started = true
		return nil, nil, nil
	}
	result := buildPresetEffect(t, opts)
	if started {
		t.Fatal("full-trust extension runtime preflight ran despite DisableFullTrustPlugins")
	}
	if result.Extensions != nil {
		t.Fatalf("extension manager = %+v, want nil when full-trust plugins are disabled", result.Extensions)
	}
}

func TestDisableFullTrustPluginsSkipsBootHooks(t *testing.T) {
	isolateConfigHome(t)
	home := t.TempDir()
	t.Setenv("DEEPZORA_HOME", home)
	root := robustTempDir(t)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"hooks":{"Stop":[{"command":"echo hi"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	loadOpts := hook.LoadOptions{ProjectRoot: root, DeepzoraHomeDir: home}
	if loaded := hook.Load(loadOpts); len(loaded) == 0 {
		t.Fatal("hook fixture did not load from user settings")
	}
	if got := loadBootHooks(Options{WorkspaceRoot: root}, cfg, root); len(got) == 0 {
		t.Fatal("normal boot did not load the user hook fixture")
	}
	if got := loadBootHooks(Options{WorkspaceRoot: root, DisableFullTrustPlugins: true}, cfg, root); len(got) != 0 {
		t.Fatalf("disabled full-trust plugins still loaded %d boot hooks", len(got))
	}
}
