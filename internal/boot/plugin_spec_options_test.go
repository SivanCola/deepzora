package boot

import (
	"net/http"
	"slices"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/plugin"
)

func TestPluginSpecsCarryOAuthHTTPClient(t *testing.T) {
	client := &http.Client{}
	specs := PluginSpecsForRootWithOptions([]config.PluginEntry{{
		Name: "remote", Type: "http", URL: "https://mcp.example.test",
	}}, "", PluginSpecOptions{OAuthHTTPClient: client})
	if len(specs) != 1 || specs[0].OAuthHTTPClient != client {
		t.Fatalf("OAuth HTTP client was not carried into plugin.Spec: %+v", specs)
	}
}

func TestPluginSpecsCarryBaseEnv(t *testing.T) {
	baseEnv := []string{"PATH=/instance/bin", "HOME=/instance/home"}
	specs := PluginSpecsForRootWithOptions([]config.PluginEntry{{
		Name: "local", Type: "stdio", Command: "echo",
	}}, "", PluginSpecOptions{BaseEnv: baseEnv})
	if len(specs) != 1 || !slices.Equal(specs[0].BaseEnv, baseEnv) {
		t.Fatalf("BaseEnv was not carried into plugin.Spec: %+v", specs)
	}
	specs[0].BaseEnv[0] = "PATH=/mutated"
	if baseEnv[0] != "PATH=/instance/bin" {
		t.Fatalf("plugin.Spec BaseEnv aliased PluginSpecOptions slice: %v", baseEnv)
	}
}

func TestControllerMCPSpecCarriesBaseEnv(t *testing.T) {
	baseEnv := []string{"PATH=/instance/bin", "HOME=/instance/home"}
	spec := plugin.Spec{Name: "configured", Type: "stdio", Command: "echo"}
	configureControllerMCPSpec(&spec, t.TempDir(), PluginSpecOptions{ConfigSource: "workspace_config", BaseEnv: baseEnv})
	if !slices.Equal(spec.BaseEnv, baseEnv) {
		t.Fatalf("controller spec BaseEnv = %v, want %v", spec.BaseEnv, baseEnv)
	}
	spec.BaseEnv[0] = "PATH=/mutated"
	if baseEnv[0] != "PATH=/instance/bin" {
		t.Fatalf("controller spec BaseEnv aliased options slice: %v", baseEnv)
	}
}
