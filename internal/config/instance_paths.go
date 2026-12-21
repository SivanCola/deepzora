package config

import (
	"path/filepath"
	"strings"
)

// InstancePaths isolates one embedded engine's persistent storage from the
// process-wide ~/.deepzora locations. Hosts that embed the engine supply an
// explicit root; all fields are absolute, cleaned paths derived from it.
type InstancePaths struct {
	Root            string
	HomeDir         string
	StateDir        string
	CacheDir        string
	SessionDir      string
	StatsDir        string
	MemoryDir       string
	ArchiveDir      string
	ConfigPath      string
	CredentialsPath string
}

// NewInstancePaths derives an isolated layout under root. Reusing the same
// root shares sessions and config exactly like sharing DEEPZORA_HOME, while
// distinct roots never share files, credentials, caches or sessions.
func NewInstancePaths(root string) *InstancePaths {
	root = strings.TrimSpace(root)
	if root == "" {
		// A blank root must fail closed instead of resolving relative paths in
		// the host working directory.
		return &InstancePaths{}
	}
	root = filepath.Clean(root)
	if !filepath.IsAbs(root) {
		// Instance paths are documented as absolute; a relative root would
		// silently depend on the host process working directory.
		return &InstancePaths{}
	}
	return &InstancePaths{
		Root:            root,
		HomeDir:         root,
		StateDir:        root,
		CacheDir:        filepath.Join(root, "cache"),
		SessionDir:      filepath.Join(root, "sessions"),
		StatsDir:        filepath.Join(root, "stats"),
		MemoryDir:       root,
		ArchiveDir:      filepath.Join(root, "archive"),
		ConfigPath:      filepath.Join(root, "config.toml"),
		CredentialsPath: filepath.Join(root, ".env"),
	}
}

// MissingReasoningWarnStateDir mirrors the global state dir under this layout.
func (p *InstancePaths) MissingReasoningWarnStateDir() string {
	if p == nil || strings.TrimSpace(p.StateDir) == "" {
		return ""
	}
	return filepath.Join(p.StateDir, "state")
}
