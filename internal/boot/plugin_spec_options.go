package boot

import (
	"net/http"
	"time"

	"github.com/SivanCola/deepzora/internal/mcplaunch"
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
	BaseEnv []string
}
