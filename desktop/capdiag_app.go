package service

import (
	"github.com/SivanCola/deepzora/internal/capdiag"
	"github.com/SivanCola/deepzora/internal/plugin"
)

// CapabilityDiagnostics returns a read-only capability report for the active
// workspace. When includeSessionRuntime is true, connected/failed/deferred
// status is merged from the active tab Host only — no new MCP processes are
// started, and no controller rebuild or session snapshot is triggered.
func (a *App) CapabilityDiagnostics(includeSessionRuntime bool) capdiag.Report {
	root, host, allowed := a.activeDiagSnapshot(includeSessionRuntime)
	opts := capdiag.Options{Root: root, Live: false, SecretPolicy: a.secretMaskPolicy()}

	if !includeSessionRuntime {
		return capdiag.Collect(opts)
	}

	opts.RuntimeHost = host
	opts.RuntimeServerAllowed = allowed
	if host == nil {
		return capdiag.CollectWithRuntimeUnavailable(opts)
	}
	return capdiag.Collect(opts)
}

// activeDiagSnapshot reads workspace root, optional Host and the active
// controller's server admission gate under one lock so a tab switch cannot pair
// project A's config with project B's runtime Host.
func (a *App) activeDiagSnapshot(includeHost bool) (root string, host *plugin.Host, allowed func(string) bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	tab := a.activeTabLocked()
	if tab == nil {
		return "", nil, nil
	}
	root = tab.WorkspaceRoot
	if includeHost && tab.Ctrl != nil {
		host = tab.Ctrl.Host()
		if gate, ok := tab.Ctrl.(interface{ MCPServerAvailable(string) bool }); ok {
			allowed = gate.MCPServerAvailable
		}
	}
	return root, host, allowed
}
