package skill

import (
	"io"

	"github.com/SivanCola/deepzora/internal/config"
)

// DiagnosticStore applies the same discovery policy in both doctor entrypoints.
// It only reads skill sources; it never starts a session or an MCP server.
// skipUserHome omits host OS-home convention roots for explicit-home
// diagnostics without changing the legacy default.
func DiagnosticStore(root, home, deepzoraHome string, cfg *config.Config, skipUserHome ...bool) *Store {
	skip := len(skipUserHome) > 0 && skipUserHome[0]
	return New(Options{
		ProjectRoot: root, HomeDir: home, DeepzoraHomeDir: deepzoraHome,
		CustomPaths: cfg.SkillCustomPaths(), ExcludedPaths: cfg.SkillExcludedPaths(),
		PluginPaths: cfg.PluginPackageSkillOwners(), PluginAgentPaths: cfg.PluginPackageAgentOwners(),
		DisabledNames: cfg.DisabledSkillNames(), MaxDepth: cfg.SkillMaxDepth(),
		SkipUserHomeConventions: skip,
		Stderr:                  io.Discard,
	})
}
