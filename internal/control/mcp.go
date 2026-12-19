package control

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/tool"
)

// mcpManager owns the session's live tool/plugin surface: the MCP plugin Host
// (live server connections), the tool Registry the executor reads each turn, and
// the session-scoped context a hot-added stdio server binds its subprocess to.
// Like approvalManager it holds the live plumbing behind its own lock, off c.mu —
// the Controller keeps the config-facing orchestration (persisting deepzora.toml
// on add/remove, building specs from entries).
//
// mu guards the lazy host creation and host-pointer reads. The registry is
// internally thread-safe (its own RWMutex) and pluginCtx is write-once, so the
// lock is held only briefly — never across the host's network/subprocess I/O.
// host is either injected at construction (the desktop shared-host path) or
// created lazily on the first connect; once set it never reverts to nil.
type mcpManager struct {
	mu        sync.Mutex
	host      *plugin.Host
	reg       *tool.Registry
	pluginCtx context.Context
	// hostProfile is the fallback surface for lazily created hosts (controllers
	// built without an injected one). An injected host's own profile wins.
	hostProfile plugin.HostProfile
	// cacheDir scopes lazily created MCP hosts to this engine instance's cache.
	cacheDir string
	// serverAllowed filters shared-host reads (prompts, resources, failures and
	// server listings) to servers admitted and enabled for this controller.
	serverAllowed func(string) bool
}

func newMcpManager(host *plugin.Host, reg *tool.Registry, pluginCtx context.Context, profile plugin.HostProfile, cacheDir ...string) mcpManager {
	base := ""
	if len(cacheDir) > 0 {
		base = cacheDir[0]
	}
	return mcpManager{host: host, reg: reg, pluginCtx: pluginCtx, hostProfile: profile.Normalize(), cacheDir: base}
}

// hostProfileOf returns the live host's profile, or the configured fallback
// when no host exists yet.
func (m *mcpManager) hostProfileOf() plugin.HostProfile {
	m.mu.Lock()
	host := m.host
	profile := m.hostProfile
	m.mu.Unlock()
	if host != nil {
		return host.Profile()
	}
	return profile.Normalize()
}

// MCPCapabilityViews returns the host's four-layer capability matrix for MCP
// status surfaces.
func (c *Controller) MCPCapabilityViews() []plugin.CapabilityView {
	if host := c.mcp.hostRef(); host != nil {
		return host.CapabilityViewsFor(c.mcp.allowsServer)
	}
	return plugin.NewHostWithProfileAndCacheDir(c.mcp.hostProfileOf(), c.mcp.cacheDir).CapabilityViews()
}

// MCPPrompts returns MCP prompts visible to this controller (admission and
// session enablement filtered on shared hosts).
func (c *Controller) MCPPrompts() []plugin.Prompt {
	if c == nil {
		return nil
	}
	return c.mcp.prompts()
}

// MCPServerNames returns connected MCP server names visible to this controller.
func (c *Controller) MCPServerNames() []string {
	if c == nil {
		return nil
	}
	return c.mcp.serverNames()
}

// MCPServers returns connected MCP server status filtered to this controller's
// admission and enabled servers. Shared hosts can contain sibling sessions'
// clients that this instance must not expose.
func (c *Controller) MCPServers() []plugin.ServerStatus {
	if c == nil {
		return nil
	}
	host := c.mcp.hostRef()
	if host == nil {
		return nil
	}
	return host.ServersFor(c.mcp.allowsServer)
}

// MCPFailures returns this controller's visible MCP startup failures.
func (c *Controller) MCPFailures() []plugin.Failure {
	if c == nil {
		return nil
	}
	return c.mcp.failures()
}

// MCPConnectingServers returns this controller's visible in-flight servers.
func (c *Controller) MCPConnectingServers() []string {
	if c == nil {
		return nil
	}
	host := c.mcp.hostRef()
	if host == nil {
		return nil
	}
	return host.ConnectingServersFor(c.mcp.allowsServer)
}

// mcpHostProfile reports the session's MCP capability profile for cache
// identity selection.
func (c *Controller) mcpHostProfile() plugin.HostProfile { return c.mcp.hostProfileOf() }

// hostRef returns the live plugin host (nil until one is injected or lazily
// created), for the SessionAPI Host() accessor and the nil-safe read wrappers.
func (m *mcpManager) hostRef() *plugin.Host {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.host
}

func (m *mcpManager) allowsServer(name string) bool {
	if m.serverAllowed == nil {
		return true
	}
	return m.serverAllowed(name)
}

// connectSpec connects (or attaches to an already-connected) MCP server and
// registers its tools, replacing any prior tools under the same prefix. Returns
// the tool count. The host's network/subprocess I/O runs off mu.
func (m *mcpManager) connectSpec(s plugin.Spec) (int, error) {
	m.mu.Lock()
	if m.host == nil {
		m.host = plugin.NewHostWithProfileAndCacheDir(m.hostProfile, m.cacheDir)
	}
	host, ctx, reg := m.host, m.pluginCtx, m.reg
	m.mu.Unlock()

	tools, err := host.Add(ctx, s)
	if err != nil {
		if !plugin.IsServerAlreadyConnected(err) {
			return 0, err
		}
		toolsCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		tools, err = host.ToolsFor(toolsCtx, s.Name)
		if err != nil {
			return 0, err
		}
	}
	if reg != nil {
		reg.ResumePrefix(plugin.ToolPrefix(s.Name))
		reg.RemovePrefix(plugin.ToolPrefix(s.Name))
		for _, t := range tools {
			reg.Add(t)
		}
	}
	return len(tools), nil
}

// registerSpecOnDemand restores one enabled server into this session's tool
// registry without starting a disconnected process. A live shared-host client
// is reused immediately; otherwise cached lazy tools (or one connect stub on a
// cache miss) start the server only when the model makes the first real call.
func (m *mcpManager) registerSpecOnDemand(s plugin.Spec) (int, error) {
	m.mu.Lock()
	if m.host == nil {
		m.host = plugin.NewHostWithProfileAndCacheDir(m.hostProfile, m.cacheDir)
	}
	host, ctx, reg := m.host, m.pluginCtx, m.reg
	m.mu.Unlock()

	var tools []tool.Tool
	if host.HasClient(s.Name) {
		toolsCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var err error
		tools, err = host.ToolsFor(toolsCtx, s.Name)
		if err != nil {
			return 0, err
		}
	} else {
		cached, _ := plugin.LoadCachedSchemaForSpecProfileAt(host.CacheDir(), s, host.Profile())
		tools = plugin.LazyToolset(s, cached, host, reg, ctx, false)
	}
	if reg != nil {
		prefix := plugin.ToolPrefix(s.Name)
		reg.ResumePrefix(prefix)
		reg.RemovePrefix(prefix)
		for _, t := range tools {
			reg.Add(t)
		}
	}
	return len(tools), nil
}

// disconnect drops a live server and its tools from the registry. Reports whether
// a live server was removed.
func (m *mcpManager) disconnect(name string) bool {
	host := m.hostRef()
	if host == nil {
		return false
	}
	prefix, ok := host.Remove(name)
	if ok {
		if reg := m.registry(); reg != nil {
			reg.RemovePrefix(prefix)
		}
	}
	return ok
}

// removeToolPrefix drops a server's tools from the registry without touching the
// host — the placeholder / not-connected path. Returns the number removed.
func (m *mcpManager) removeToolPrefix(name string) int {
	reg := m.registry()
	if reg == nil {
		return 0
	}
	return reg.RemovePrefix(plugin.ToolPrefix(name))
}

// suspendToolPrefix hides a server's tools from this session's registry while a
// shared host keeps the client alive for sibling sessions.
func (m *mcpManager) suspendToolPrefix(name string) bool {
	reg := m.registry()
	if reg == nil {
		return false
	}
	reg.SuspendPrefix(plugin.ToolPrefix(name))
	return true
}

// registerTool adds a built-in tool to the live registry (e.g. the slash-command
// tool rebuilt by ReloadCommands). No-op when no registry is bound.
func (m *mcpManager) registerTool(t tool.Tool) {
	if reg := m.registry(); reg != nil {
		reg.Add(t)
	}
}

// registry returns the shared tool registry under mu (write-once, but read under
// the lock for consistency with the host pointer).
func (m *mcpManager) registry() *tool.Registry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reg
}

// serverNames lists the live server names (nil when no host is connected).
func (m *mcpManager) serverNames() []string {
	h := m.hostRef()
	if h == nil {
		return nil
	}
	names := h.ServerNames()
	out := make([]string, 0, len(names))
	for _, name := range names {
		if m.allowsServer(name) {
			out = append(out, name)
		}
	}
	return out
}

// hasServer reports whether a server is live.
func (m *mcpManager) hasServer(name string) bool {
	return slices.Contains(m.serverNames(), name)
}

// prompts lists the live MCP prompts (nil when no host is connected).
func (m *mcpManager) prompts() []plugin.Prompt {
	h := m.hostRef()
	if h == nil {
		return nil
	}
	prompts := h.Prompts()
	out := make([]plugin.Prompt, 0, len(prompts))
	for _, prompt := range prompts {
		if m.allowsServer(prompt.Server) {
			out = append(out, prompt)
		}
	}
	return out
}

// failures lists the recorded MCP startup failures (nil when no host).
func (m *mcpManager) failures() []plugin.Failure {
	h := m.hostRef()
	if h == nil {
		return nil
	}
	failures := h.Failures()
	out := make([]plugin.Failure, 0, len(failures))
	for _, failure := range failures {
		if m.allowsServer(failure.Name) {
			out = append(out, failure)
		}
	}
	return out
}

// readResource reads an MCP resource. Errors when no host is connected.
func (m *mcpManager) readResource(ctx context.Context, server, uri string) (string, error) {
	h := m.hostRef()
	if h == nil {
		return "", fmt.Errorf("no MCP servers connected")
	}
	if !m.allowsServer(server) {
		return "", fmt.Errorf("MCP server %q is not available in this session", server)
	}
	return h.ReadResource(ctx, server, uri)
}
