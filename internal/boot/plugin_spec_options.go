package boot

import (
	"net/http"
	"strings"
	"time"

	"github.com/SivanCola/deepzora/internal/mcplaunch"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/secrets"
)

// PluginSpecOptions carries host runtime policy into plugin specifications.
type PluginSpecOptions struct {
	DefaultStartupTimeout time.Duration
	DefaultCallTimeout    time.Duration
	LaunchManager         *mcplaunch.Manager
	ConfigSource          string
	StateHome             string
	WriterRoots           []string
	ForbidReadRoots       []string
	Network               bool
	PackageOwners         map[string]string
	OAuthHTTPClient       *http.Client
	// BaseEnv is the instance-filtered subprocess environment for stdio MCP
	// servers. It is copied onto specs built from these options (including the
	// dynamic install_source connector callback).
	BaseEnv      []string
	SecretPolicy *secrets.Policy
}

// configureControllerMCPSpec applies host policy to specs built by the
// controller for direct connect/reconnect requests. It copies BaseEnv so
// instance controllers never launch stdio MCP servers with the host env.
func configureControllerMCPSpec(spec *plugin.Spec, root string, opts PluginSpecOptions) {
	if spec == nil {
		return
	}
	spec.LaunchManager = opts.LaunchManager
	if strings.TrimSpace(spec.ConfigSource) == "" {
		spec.ConfigSource = opts.ConfigSource
	}
	if spec.DefaultStartupTimeout <= 0 {
		spec.DefaultStartupTimeout = opts.DefaultStartupTimeout
	}
	if opts.BaseEnv != nil {
		spec.BaseEnv = append([]string(nil), opts.BaseEnv...)
	}
	if opts.SecretPolicy != nil {
		spec.SecretPolicy = opts.SecretPolicy
	}
	applyMCPIsolation(spec, root, opts)
}
