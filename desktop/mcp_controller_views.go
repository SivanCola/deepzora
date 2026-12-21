package service

import (
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/plugin"
)

// Controller MCP views are admission/enabled filtered on shared hosts. Older
// SessionAPI fakes without the filtered methods keep the raw Host view.
func controllerMCPServers(ctrl control.SessionAPI) []plugin.ServerStatus {
	if ctrl == nil {
		return nil
	}
	if scoped, ok := ctrl.(interface{ MCPServers() []plugin.ServerStatus }); ok {
		return scoped.MCPServers()
	}
	host := ctrl.Host()
	if host == nil {
		return nil
	}
	return host.Servers()
}

func controllerMCPFailures(ctrl control.SessionAPI) []plugin.Failure {
	if ctrl == nil {
		return nil
	}
	if scoped, ok := ctrl.(interface{ MCPFailures() []plugin.Failure }); ok {
		return scoped.MCPFailures()
	}
	host := ctrl.Host()
	if host == nil {
		return nil
	}
	return host.Failures()
}

func controllerMCPPrompts(ctrl control.SessionAPI) []plugin.Prompt {
	if ctrl == nil {
		return nil
	}
	if scoped, ok := ctrl.(interface{ MCPPrompts() []plugin.Prompt }); ok {
		return scoped.MCPPrompts()
	}
	host := ctrl.Host()
	if host == nil {
		return nil
	}
	return host.Prompts()
}

func controllerMCPServerNames(ctrl control.SessionAPI) []string {
	if ctrl == nil {
		return nil
	}
	if scoped, ok := ctrl.(interface{ MCPServerNames() []string }); ok {
		return scoped.MCPServerNames()
	}
	host := ctrl.Host()
	if host == nil {
		return nil
	}
	return host.ServerNames()
}

func controllerMCPConnectingServers(ctrl control.SessionAPI) []string {
	if ctrl == nil {
		return nil
	}
	if scoped, ok := ctrl.(interface{ MCPConnectingServers() []string }); ok {
		return scoped.MCPConnectingServers()
	}
	host := ctrl.Host()
	if host == nil {
		return nil
	}
	return host.ConnectingServers()
}
