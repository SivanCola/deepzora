package boot

import (
	"fmt"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/extension"
)

// emitProjectMCPDecisionNotice tells the user which project-declared servers are
// off pending their decision, with what each would run. Suppression is scoped to
// the runtime owner (one controller lineage), so independent engine instances
// each see their own notice while a rebuild of the same lineage stays quiet.
func emitProjectMCPDecisionNotice(sink event.Sink, cfg *config.Config, root, home string, owner *extension.RuntimeOwner) {
	if sink == nil || cfg == nil {
		return
	}
	var lines []string
	local := map[string]struct{}{}
	store := config.NewMCPActivationStore(home)
	if strings.TrimSpace(home) == "" {
		store = config.DefaultMCPActivationStore()
	}
	for _, p := range cfg.Plugins {
		d := config.MCPServerDecisionWithStore(p, root, store)
		if !d.AwaitsUser() {
			continue
		}
		if home == "" {
			home = config.DeepzoraHomeDir()
		}
		key := strings.Join([]string{home, root, p.Name, d.Code(), config.MCPLaunchLine(p)}, "\x00")
		if owner != nil {
			if !owner.MarkNoticeOnce("project-mcp-decision\x00" + key) {
				continue
			}
		} else {
			if _, seen := local[key]; seen {
				continue
			}
			local[key] = struct{}{}
		}
		lines = append(lines, fmt.Sprintf("  %s [%s]: %s", p.Name, d.Code(), config.MCPLaunchLine(p)))
	}
	if len(lines) == 0 {
		return
	}
	sink.Emit(event.Event{
		Kind: event.Notice, Level: event.LevelWarn,
		Text: "This project declares MCP servers that stay off until you enable them.",
		Detail: strings.Join(lines, "\n") +
			"\nReview each one (full declaration: `deepzora mcp get <name>`), then enable it with `deepzora mcp enable <name>`, /mcp connect, or the MCP panel.",
	})
}
