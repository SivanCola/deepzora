package pluginpkg

import "strings"

// PermissionTier is the highest permission level a plugin package needs to
// perform its declared work. It follows the plugin authorization model:
//   - basic: themes, prompts, commands, skills and agents; no direct file,
//     network or process access (engine tools still require approval).
//   - restricted: remote HTTP/SSE MCP servers or context-file hooks; requests
//     are mediated by the engine/host.
//   - full_trust: a v2 runtime process, a command hook, or a local stdio MCP
//     server that can run directly on the machine outside engine mediation.
type PermissionTier string

const (
	PermissionBasic      PermissionTier = "basic"
	PermissionRestricted PermissionTier = "restricted"
	PermissionFullTrust  PermissionTier = "full_trust"
)

func (t PermissionTier) String() string { return string(t) }

func (t PermissionTier) rank() int {
	switch t {
	case PermissionFullTrust:
		return 3
	case PermissionRestricted:
		return 2
	default:
		return 1
	}
}

// PermissionTier returns the highest permission tier required by the package.
func (p Package) PermissionTier() PermissionTier {
	return p.Manifest.PermissionTier()
}

// PermissionTier classifies a manifest by the highest-permission component it
// declares. Empty or UI-only packages are basic; command processes, local MCP
// servers and v2 runtimes are full trust.
func (m Manifest) PermissionTier() PermissionTier {
	tier := PermissionBasic
	raise := func(next PermissionTier) {
		if next.rank() > tier.rank() {
			tier = next
		}
	}
	if m.Runtime != nil {
		raise(PermissionFullTrust)
	}
	for _, hooks := range m.Hooks {
		for _, hook := range hooks {
			if strings.TrimSpace(hook.Command) != "" || hook.ShellCommand {
				raise(PermissionFullTrust)
			} else if strings.TrimSpace(hook.ContextFile) != "" {
				raise(PermissionRestricted)
			}
		}
	}
	for _, server := range m.MCPServers {
		if mcpServerIsLocalProcess(server) {
			raise(PermissionFullTrust)
		} else {
			raise(PermissionRestricted)
		}
	}
	return tier
}

func mcpServerIsLocalProcess(server MCPServer) bool {
	switch strings.ToLower(strings.TrimSpace(server.Type)) {
	case "http", "streamable-http", "streamable_http", "sse":
		return false
	default:
		return true
	}
}
