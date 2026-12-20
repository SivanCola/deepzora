package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/SivanCola/deepzora/internal/boot"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/mcpdiag"
	"github.com/SivanCola/deepzora/internal/mcplaunch"
	"github.com/SivanCola/deepzora/internal/netclient"
	"github.com/SivanCola/deepzora/internal/plugin"
)

func (a *App) mcpLaunchSpecForEntry(root string, entry config.PluginEntry) (plugin.Spec, error) {
	cfg, err := config.LoadForRoot(root)
	if err != nil {
		return plugin.Spec{}, err
	}
	return a.mcpLaunchSpecForEntryWithConfig(root, entry, cfg)
}

func (a *App) mcpLaunchSpecForEntryWithConfig(root string, entry config.PluginEntry, cfg *config.Config) (plugin.Spec, error) {
	oauthHTTPClient, err := netclient.NewHTTPClient(cfg.NetworkProxySpec(), netclient.TransportOptions{})
	if err != nil {
		return plugin.Spec{}, err
	}
	specs := boot.PluginSpecsForRootWithOptions([]config.PluginEntry{entry}, root, boot.PluginSpecOptions{
		DefaultCallTimeout: time.Duration(cfg.MCPCallTimeoutSeconds()) * time.Second,
		LaunchManager:      mcplaunch.ForWorkspace(config.DeepzoraHomeDir(), root),
		ConfigSource:       "workspace_config", StateHome: config.DeepzoraHomeDir(),
		WriterRoots: cfg.WriteRootsForRoot(root), ForbidReadRoots: boot.RuntimeForbidReadRootsWithPolicy(cfg, root, desktopSecretPolicy(cfg)),
		Network: cfg.Sandbox.Network, OAuthHTTPClient: oauthHTTPClient,
	})
	if len(specs) != 1 {
		return plugin.Spec{}, fmt.Errorf("failed to build MCP server %q", entry.Name)
	}
	return specs[0], nil
}

var desktopAuthorizeHTTPMCP = plugin.AuthorizeHTTPMCP

func validatedMCPAuthorizationURL(rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("MCP authorization page must use a credential-free http(s) URL")
	}
	return u.String(), nil
}

var desktopOpenMCPAuthorizationURL = func(a *App, rawURL string) error {
	if a == nil || a.ctx == nil {
		return fmt.Errorf("desktop runtime is not ready to open the authorization page")
	}
	target, err := validatedMCPAuthorizationURL(rawURL)
	if err != nil {
		return err
	}
	if a.localWeb {
		if a.externalURLOpener == nil {
			return fmt.Errorf("Web browser opener is not configured")
		}
		if err := a.externalURLOpener(target); err != nil {
			return fmt.Errorf("open MCP authorization page in browser: %w", err)
		}
		return nil
	}
	a.nativeHost().OpenExternal(a.ctx, target)
	return nil
}

// AuthenticateMCPServer authorizes a remote MCP in private Deepzora state and
// reconnects every controller sharing the active host.
func (a *App) AuthenticateMCPServer(name string) error {
	tab, ctrl, root := a.activeMCPRuntime()
	if tab == nil || ctrl == nil {
		return fmt.Errorf("no active session")
	}
	entry, found, err := desktopEffectiveMCPServer(root, name)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no configured MCP server named %q", name)
	}
	if gate, ok := ctrl.(interface{ MCPServerAvailable(string) bool }); ok && !gate.MCPServerAvailable(name) {
		return fmt.Errorf("MCP server %q is excluded by the active session preset or instance tool ceiling", name)
	}
	if !mcpdiag.CanUseHTTPMCPOAuth(entry.Type, entry.URL, mcpdiag.HasAuthConfig(entry.Headers, entry.Env, entry.URL)) {
		return fmt.Errorf("MCP OAuth is only available for Streamable HTTP MCP servers without configured authentication")
	}
	spec, err := a.mcpLaunchSpecForEntry(root, entry)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if a.ctx != nil {
		ctx = a.ctx
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := desktopAuthorizeHTTPMCP(ctx, spec, func(rawURL string) error {
		return desktopOpenMCPAuthorizationURL(a, rawURL)
	}); err != nil {
		return err
	}
	// Authorization waits for a browser round-trip, so the active tab may have
	// changed. Reconnect the captured runtime instead of whichever workspace is
	// active when the callback completes.
	defer a.lockMCPMutation("authenticate")()
	return a.reconnectMCPServerForRuntime(tab, ctrl, root, name)
}

// ClearMCPServerAuthentication removes Deepzora-owned auth state without
// signing out the third-party browser session or removing the server.
func (a *App) ClearMCPServerAuthentication(name string) error {
	defer a.lockMCPMutation("clear-auth")()
	tab, ctrl, root := a.activeMCPRuntime()
	if tab == nil || ctrl == nil {
		return fmt.Errorf("no active session")
	}
	host, releaseGates, err := a.lockMCPHostTurnGates("MCP server", ctrl)
	if err != nil {
		return err
	}
	defer releaseGates()
	controllers := a.mcpControllersSharingHost(host, name, ctrl)
	if err := ensureMCPServerDirectlyWritable(root, name); err != nil {
		return err
	}
	entry, found, err := desktopEffectiveMCPServer(root, name)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no configured MCP server named %q", name)
	}
	specs := boot.PluginSpecsForRootWithOptions([]config.PluginEntry{entry}, root, boot.PluginSpecOptions{
		DefaultCallTimeout: 30 * time.Second, ConfigSource: string(entry.Source),
		StateHome: config.DeepzoraHomeDir(), Network: true,
	})
	if len(specs) == 1 {
		if _, err := plugin.ClearHTTPMCPOAuth(specs[0]); err != nil {
			return err
		}
	}
	if err := config.KeepMCPDecisionAcross(root, name, func() (config.PluginEntry, error) {
		updated, _, _, err := config.ClearPluginAuthenticationInSourceForRoot(root, name)
		return updated, err
	}); err != nil {
		return err
	}
	disconnectMCPServerControllers(name, ctrl, controllers)
	if host != nil {
		host.ClearFailure(name)
	}
	// Auth state is authoritative configuration for in-flight controller builds.
	a.bumpExtensionGeneration()
	return nil
}
