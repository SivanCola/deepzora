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

// AuthorizedPermissionTier returns the recorded approved tier, or empty when
// the installed record predates explicit authorization tracking.
func (p InstalledPlugin) AuthorizedPermissionTier() PermissionTier {
	switch PermissionTier(strings.TrimSpace(p.AuthorizedTier)) {
	case PermissionBasic, PermissionRestricted, PermissionFullTrust:
		return PermissionTier(strings.TrimSpace(p.AuthorizedTier))
	default:
		return ""
	}
}

// HasRecordedAuthorization reports whether the installed record carries a
// non-empty authorization value. Only truly empty legacy records are exempt
// from tier coverage; non-empty unknown values must fail closed.
func (p InstalledPlugin) HasRecordedAuthorization() bool {
	return strings.TrimSpace(p.AuthorizedTier) != ""
}

// AuthorizationCovers reports whether the recorded approval covers tier.
// Unrecorded or unknown authorization tiers never cover any tier.
func (p InstalledPlugin) AuthorizationCovers(tier PermissionTier) bool {
	authorized := p.AuthorizedPermissionTier()
	return authorized != "" && authorized.rank() >= tier.rank()
}

// AuthorizationSatisfiedBy reports whether an installed record approved the
// package's current highest permission tier.
func (p Package) AuthorizationSatisfiedBy(installed InstalledPlugin) bool {
	return installed.AuthorizationCovers(p.PermissionTier())
}

// AuthorizationSatisfied reports whether this installed package may load under
// its recorded authorization. An unrecorded legacy tier stays allowed for
// backward compatibility; a recorded tier that no longer covers the package's
// current highest tier (for example after an in-place manifest upgrade) fails
// closed until the user approves the package again.
func (p InstalledPackage) AuthorizationSatisfied() bool {
	if !p.Installed.HasRecordedAuthorization() {
		return true
	}
	return p.Package.AuthorizationSatisfiedBy(p.Installed)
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
