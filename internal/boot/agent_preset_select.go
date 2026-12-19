package boot

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/plugin"
	"github.com/SivanCola/deepzora/internal/session"
	"github.com/SivanCola/deepzora/internal/tool"
)

// AgentPresetDirs are the preset roots for a workspace.
func AgentPresetDirs(root string) agentpreset.Dirs {
	dirs := agentpreset.Dirs{Project: filepath.Join(root, ".deepzora", "presets")}
	if home := config.DeepzoraHomeDir(); home != "" {
		dirs.User = filepath.Join(home, "presets")
	}
	return dirs
}

// resolveAgentPreset inherits identity separately from the latest definition.
// Explicit overrides apply only before any turn; a missing recorded definition
// keeps its id while temporarily running the default agent.
func resolveAgentPreset(ctx context.Context, root string, opts Options, sink event.Sink) (agentpreset.Preset, error) {
	if source, ok := opts.TeamSeat.(interface {
		PresetDefinition() (agentpreset.Preset, error)
	}); ok {
		return source.PresetDefinition()
	}
	id, recorded := agentpreset.NormalizeID(opts.AgentPreset), false
	var projection *session.Projection
	if opts.AgentPresetSource != nil {
		if opts.SessionService == nil {
			return agentpreset.Preset{}, errors.New("agent preset source requires a session service")
		}
		snapshot, err := opts.SessionService.Query().Snapshot(ctx, *opts.AgentPresetSource)
		if err != nil {
			return agentpreset.Preset{}, fmt.Errorf("read agent preset source: %w", err)
		}
		projection = &snapshot.Projection
	} else if opts.SessionRuntime != nil {
		snapshot := opts.SessionRuntime.Session().ExecutionSnapshot()
		projection = &snapshot.Projection
	}
	if projection != nil {
		id, recorded = agentpreset.NormalizeID(projection.AgentPreset), true
	}
	if opts.AgentPresetOverride != nil {
		if projection != nil && projection.HasTurns() {
			return agentpreset.Preset{}, control.ErrAgentPresetLocked
		}
		id, recorded = agentpreset.NormalizeID(*opts.AgentPresetOverride), false
	}
	preset, err := agentpreset.Resolve(opts.agentPresetDirs(root), id)
	switch {
	case err == nil:
		return preset, nil
	case recorded && errors.Is(err, agentpreset.ErrNotFound):
		sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: fmt.Sprintf("agent preset %q is no longer defined; this session runs the default agent until it is restored", id)})
		return agentpreset.Missing(id), nil
	default:
		return agentpreset.Preset{}, err
	}
}

func agentPresetFingerprint(p agentpreset.Preset) string {
	// The icon is display-only; changing it must not look like a runtime change.
	p.Icon = ""
	p.IconImage = ""
	p.IconColor = ""
	return p.ID + "\x00" + agentpreset.Render(p)
}

// TeamPresetFingerprint lets the Desktop owner compare saved and applied
// definitions without reading system prompt or tool bytes from the renderer.
func TeamPresetFingerprint(p agentpreset.Preset) string { return agentPresetFingerprint(p) }

// presetID is the form recorded on controllers and sessions: empty = default.
func presetID(p agentpreset.Preset) string {
	if p.IsDefault() {
		return ""
	}
	return p.ID
}

// applyAgentPresetTools installs the preset's admission on the executor
// registry and MCP runtime. It runs before tools are registered so every later
// Add, including MCP hot-connects, passes through the same filter.
func applyAgentPresetTools(p agentpreset.Preset, reg *tool.Registry) {
	reg.SetAdmission(p.ToolAdmission(plugin.ToolPrefix))
}

// effectiveMCPServerAdmission returns the combined whole-server allowlist for
// a controller: the session preset and the application ToolCeiling can only
// narrow each other. Nil means neither layer restricts servers. The predicate
// gates eager connections, background catalog discovery and the capability
// runtime, so a server refused by either layer never starts a process, is
// never attached to a shared host client, and never enters the catalog.
func effectiveMCPServerAdmission(p agentpreset.Preset, ceiling []string) func(string) bool {
	if p.Unrestricted() && ceiling == nil {
		return nil
	}
	var ceilingAdmit func(string) bool
	if ceiling != nil {
		ceilingAdmit = agentpreset.ToolCeilingAdmitsMCPServer(ceiling, plugin.ToolPrefix)
	}
	return func(server string) bool {
		if !p.Unrestricted() && !p.AdmitsMCPServer(server) {
			return false
		}
		if ceilingAdmit != nil && !ceilingAdmit(server) {
			return false
		}
		return true
	}
}

func applyAgentPresetMCP(p agentpreset.Preset, ceiling []string, runtime *agent.MCPCapabilityRuntime) {
	if admit := effectiveMCPServerAdmission(p, ceiling); admit != nil {
		runtime.SetServerAdmission(admit)
	}
}

func reportUnmatchedPresetTools(p agentpreset.Preset, reg *tool.Registry, sink event.Sink) {
	if missing := p.UnmatchedTools(reg.AllNames()); len(missing) > 0 {
		sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: fmt.Sprintf("agent preset %q lists unavailable tools: %s", p.ID, strings.Join(missing, ", "))})
	}
}
