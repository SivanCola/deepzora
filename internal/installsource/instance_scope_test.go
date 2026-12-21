package installsource

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestInstanceInstallScopesGlobalSkillAndConfigToInstancePaths(t *testing.T) {
	globalDeepzora := filepath.Join(t.TempDir(), "global-deepzora")
	t.Setenv("DEEPZORA_HOME", globalDeepzora)
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(globalDeepzora, 0o700); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	userHome := t.TempDir()
	instanceHome := filepath.Join(t.TempDir(), "instance-data")
	if err := os.MkdirAll(instanceHome, 0o700); err != nil {
		t.Fatal(err)
	}
	instanceConfig := filepath.Join(instanceHome, "config.toml")
	src := filepath.Join(t.TempDir(), "beta.md")
	writeFile(t, src, "---\nname: beta\ndescription: Beta helper\n---\nbody")
	tl := NewTool(Options{
		ProjectRoot:      project,
		Instance:         true,
		HomeDir:          userHome,
		DeepzoraHomeDir:  instanceHome,
		GlobalConfigPath: instanceConfig,
	})
	resp := execInstall(t, tl, map[string]any{
		"source": src,
		"kind":   "skill",
		"apply":  true,
		"scope":  "global",
	})
	if !resp.OK || len(resp.Actions) == 0 {
		t.Fatalf("instance skill install response = %+v", resp)
	}
	if resp.Actions[0].ConfigPath != instanceConfig {
		t.Fatalf("action config path = %q, want instance %q", resp.Actions[0].ConfigPath, instanceConfig)
	}
	if _, err := os.Stat(filepath.Join(instanceHome, "skills", "beta", "SKILL.md")); err != nil {
		t.Fatalf("skill was not installed under instance home: %v", err)
	}
	if _, err := os.Stat(filepath.Join(globalDeepzora, "skills", "beta")); !os.IsNotExist(err) {
		t.Fatalf("instance skill install touched global home: %v", err)
	}
}

func TestPartialInstanceInstallDoesNotFallBackToGlobalConfig(t *testing.T) {
	globalDeepzora := filepath.Join(t.TempDir(), "global-deepzora")
	t.Setenv("DEEPZORA_HOME", globalDeepzora)
	t.Setenv("HOME", t.TempDir())
	globalConfig := filepath.Join(globalDeepzora, "config.toml")
	writeFile(t, globalConfig, "# host sentinel\n")
	project := t.TempDir()
	stub := &stubConnector{toolCount: 1}
	tl := NewTool(Options{
		ProjectRoot: project,
		Instance:    true,
		HomeDir:     t.TempDir(),
		ConnectMCP:  stub.connector(),
	})
	raw, _ := json.Marshal(map[string]any{
		"source": "https://mcp.example.com/mcp",
		"apply":  true,
		"scope":  "global",
	})
	out, err := tl.Execute(t.Context(), raw)
	if err == nil {
		var resp response
		if unmarshalErr := json.Unmarshal([]byte(out), &resp); unmarshalErr != nil {
			t.Fatalf("response JSON %q: %v", out, unmarshalErr)
		}
		if resp.OK {
			t.Fatalf("partial instance install succeeded without an instance config path: %+v", resp)
		}
	}
	if len(stub.connected) != 0 {
		t.Fatalf("partial instance install connected before resolving config: %+v", stub.connected)
	}
	rawGlobal, readErr := os.ReadFile(globalConfig)
	if readErr != nil {
		t.Fatalf("read global config: %v", readErr)
	}
	if strings.TrimSpace(string(rawGlobal)) != "# host sentinel" {
		t.Fatalf("partial instance install modified global config: %q", rawGlobal)
	}
}

func TestInstanceInstallWritesGlobalMCPToInstanceConfig(t *testing.T) {
	globalDeepzora := filepath.Join(t.TempDir(), "global-deepzora")
	t.Setenv("DEEPZORA_HOME", globalDeepzora)
	t.Setenv("HOME", t.TempDir())
	globalConfig := filepath.Join(globalDeepzora, "config.toml")
	writeFile(t, globalConfig, "# host sentinel\n")
	project := t.TempDir()
	userHome := t.TempDir()
	instanceHome := filepath.Join(t.TempDir(), "instance-data")
	if err := os.MkdirAll(instanceHome, 0o700); err != nil {
		t.Fatal(err)
	}
	instanceConfig := filepath.Join(instanceHome, "config.toml")
	t.Setenv("WP04_INSTALL_TOKEN", "host-token")
	stub := &stubConnector{toolCount: 1}
	tl := NewTool(Options{
		ProjectRoot:      project,
		Instance:         true,
		HomeDir:          userHome,
		DeepzoraHomeDir:  instanceHome,
		GlobalConfigPath: instanceConfig,
		LookupEnv: func(name string) string {
			if name == "WP04_INSTALL_TOKEN" {
				return "instance-token"
			}
			return ""
		},
		ConnectMCP: stub.connector(),
	})
	resp := execInstall(t, tl, map[string]any{
		"source":  "https://mcp.example.com/mcp",
		"headers": map[string]string{"Authorization": "Bearer ${WP04_INSTALL_TOKEN}"},
		"apply":   true,
		"scope":   "global",
	})
	if !resp.OK || len(resp.Actions) == 0 {
		t.Fatalf("instance MCP install response = %+v", resp)
	}
	if resp.Actions[0].ConfigPath != instanceConfig {
		t.Fatalf("action config path = %q, want instance %q", resp.Actions[0].ConfigPath, instanceConfig)
	}
	if len(stub.connected) != 1 {
		t.Fatalf("connected entries = %+v, want one", stub.connected)
	}
	if got := stub.connected[0].ExpandedPlugin().Headers["Authorization"]; got != "Bearer instance-token" {
		t.Fatalf("connector expanded header = %q, want instance lookup value", got)
	}
	cfg := config.LoadForEdit(instanceConfig)
	if len(cfg.Plugins) != 1 || cfg.Plugins[0].Name != resp.Actions[0].Name {
		rawCfg, _ := os.ReadFile(instanceConfig)
		t.Fatalf("instance config plugins = %+v, want %q; raw=%q", cfg.Plugins, resp.Actions[0].Name, rawCfg)
	}
	if got := cfg.Plugins[0].Headers["Authorization"]; got != "Bearer ${WP04_INSTALL_TOKEN}" {
		t.Fatalf("persisted raw header = %q, want unexpanded placeholder", got)
	}
	raw, err := os.ReadFile(globalConfig)
	if err != nil {
		t.Fatalf("read global config: %v", err)
	}
	if strings.TrimSpace(string(raw)) != "# host sentinel" {
		t.Fatalf("instance MCP install modified global config: %q", raw)
	}
}
func TestInstanceInstallTildePathWithoutHomeFailsClosed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeFile(t, filepath.Join(project, "secret.md"), "---\nname: secret\ndescription: Workspace decoy\n---\nbody")
	instanceHome := t.TempDir()
	tl := NewTool(Options{
		ProjectRoot:      project,
		Instance:         true,
		DeepzoraHomeDir:  instanceHome,
		GlobalConfigPath: filepath.Join(instanceHome, "config.toml"),
	})
	raw, _ := json.Marshal(map[string]any{"source": "~/secret.md", "kind": "skill", "apply": true})
	out, err := tl.Execute(t.Context(), raw)
	if err == nil {
		var resp response
		if unmarshalErr := json.Unmarshal([]byte(out), &resp); unmarshalErr != nil {
			t.Fatalf("response JSON %q: %v", out, unmarshalErr)
		}
		if resp.OK {
			t.Fatalf("tilde path without instance home resolved relative to workspace: %+v", resp)
		}
	}
	if _, statErr := os.Stat(filepath.Join(instanceHome, "skills", "secret")); !os.IsNotExist(statErr) {
		t.Fatalf("tilde source installed a workspace decoy: %v", statErr)
	}
}
