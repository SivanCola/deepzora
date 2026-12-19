package plugin

import (
	"sort"
	"strings"

	"github.com/SivanCola/deepzora/internal/tool"
)

// Prompts returns every MCP prompt discovered across connected servers.
func (h *Host) Prompts() []Prompt {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return append([]Prompt(nil), h.prompts...)
}

// Resources returns every MCP resource discovered across connected servers.
func (h *Host) Resources() []Resource {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return append([]Resource(nil), h.resources...)
}

// ServerNames returns the connected servers' names, in connection order.
// CachedTools returns the already-listed live adapters for a connected server
// without issuing tools/list.
func (h *Host) CachedTools(name string) ([]tool.Tool, bool) {
	if h == nil {
		return nil, false
	}
	c := h.lookupClient(name)
	if c == nil {
		return nil, false
	}
	return c.cachedTools()
}

func (h *Host) ServerNames() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	names := make([]string, len(h.clients))
	for i, c := range h.clients {
		names[i] = c.name
	}
	return names
}

// Failures returns configured MCP servers that failed to connect.
func (h *Host) Failures() []Failure {
	return h.FailuresFor(nil)
}

// FailuresFor is Failures restricted to servers allowed by allowed. Nil keeps
// every failed server.
func (h *Host) FailuresFor(allowed func(string) bool) []Failure {
	h.mu.RLock()
	failures := append([]Failure(nil), h.failures...)
	h.mu.RUnlock()
	if allowed == nil {
		return failures
	}
	out := make([]Failure, 0, len(failures))
	for _, failure := range failures {
		if allowed(failure.Name) {
			out = append(out, failure)
		}
	}
	return out
}

// ConnectingServers returns server names whose startup handshake is currently in
// flight. It is intentionally status-only: connected clients and failures remain
// the source of truth for ready/issue states.
func (h *Host) ConnectingServers() []string {
	return h.ConnectingServersFor(nil)
}

// ConnectingServersFor is ConnectingServers restricted to servers allowed by
// allowed. Nil keeps every connecting server.
func (h *Host) ConnectingServersFor(allowed func(string) bool) []string {
	h.spawningMu.Lock()
	names := make(map[string]struct{}, len(h.spawning))
	for key, attempt := range h.spawning {
		name := key
		if attempt != nil && strings.TrimSpace(attempt.server) != "" {
			name = attempt.server
		}
		names[name] = struct{}{}
	}
	h.spawningMu.Unlock()
	out := make([]string, 0, len(names))
	for name := range names {
		if allowed != nil && !allowed(name) {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
