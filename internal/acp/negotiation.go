package acp

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
)

const (
	// ApplicationConfigSchemaVersion is the supported schema for optional
	// application config restrictions negotiated over ACP _meta.
	ApplicationConfigSchemaVersion = 1
	PresetsSchemaVersion           = 1
	ModulesSchemaVersion           = 1
	UISchemaVersion                = 1
)

// Agent-visible UI surface names. Session requests may narrow this set; an
// unsupported required surface fails negotiation rather than silently downgrading.
var agentUISurfaces = []string{"text", "tool_cards", "plan", "extension_surface"}

// Agent-controllable module names. Unknown module restrictions fail negotiation.
var agentModules = []string{"coding", "browser", "team", "scheduler", "bots"}

// ApplicationConfigCapability advertises optional per-session application
// configuration support in initialize.
type ApplicationConfigCapability struct {
	Supported     bool `json:"supported"`
	SchemaVersion int  `json:"schemaVersion"`
}

// PresetCapability advertises optional agent preset selection.
type PresetCapability struct {
	Supported     bool `json:"supported"`
	SchemaVersion int  `json:"schemaVersion"`
}

// ModuleCapability advertises optional module enable/disable restrictions.
type ModuleCapability struct {
	Supported     bool     `json:"supported"`
	SchemaVersion int      `json:"schemaVersion"`
	Known         []string `json:"known,omitempty"`
}

// UICapability advertises interface surface capabilities.
type UICapability struct {
	Supported     bool     `json:"supported"`
	SchemaVersion int      `json:"schemaVersion"`
	Surfaces      []string `json:"surfaces,omitempty"`
}

// ClientRequiredCapability describes a client capability requirement from
// clientCapabilities._meta["deepzora.com"]. When Required is true and the agent
// cannot satisfy the requested version/surface, initialize fails instead of
// opening an unrestricted session.
type ClientRequiredCapability struct {
	Supported     bool `json:"supported,omitempty"`
	SchemaVersion int  `json:"schemaVersion,omitempty"`
	Required      bool `json:"required,omitempty"`
}

type ClientUICapability struct {
	Supported     bool     `json:"supported,omitempty"`
	SchemaVersion int      `json:"schemaVersion,omitempty"`
	Required      bool     `json:"required,omitempty"`
	Surfaces      []string `json:"surfaces,omitempty"`
}

type clientNegotiationCapabilities struct {
	ApplicationConfig *ClientRequiredCapability `json:"applicationConfig,omitempty"`
	Presets           *ClientRequiredCapability `json:"presets,omitempty"`
	Modules           *ClientRequiredCapability `json:"modules,omitempty"`
	UI                *ClientUICapability       `json:"ui,omitempty"`
}

// SessionApplicationConfig is the optional per-session application restriction
// block carried in session/new|load|resume _meta["deepzora.com"]["applicationConfig"].
// Nil pointer fields preserve "unset"; a pointer to an empty slice explicitly
// admits no entries (ToolCeiling/BuiltinTools).
type SessionApplicationConfig struct {
	SchemaVersion  int             `json:"schemaVersion,omitempty"`
	Preset         string          `json:"preset,omitempty"`
	ToolCeiling    *[]string       `json:"toolCeiling,omitempty"`
	BuiltinTools   *[]string       `json:"builtinTools,omitempty"`
	Modules        map[string]bool `json:"modules,omitempty"`
	PermissionMode string          `json:"permissionMode,omitempty"`
}

// SessionUIConfig narrows the interface surfaces a session may emit.
type SessionUIConfig struct {
	Surfaces []string `json:"surfaces,omitempty"`
}

type sessionNegotiationRequest struct {
	ApplicationConfig *SessionApplicationConfig `json:"applicationConfig,omitempty"`
	UI                *SessionUIConfig          `json:"ui,omitempty"`
}

func cloneApplicationConfig(in *SessionApplicationConfig) *SessionApplicationConfig {
	if in == nil {
		return nil
	}
	out := *in
	if in.ToolCeiling != nil {
		v := append([]string{}, (*in.ToolCeiling)...)
		if v == nil {
			v = []string{}
		}
		out.ToolCeiling = &v
	}
	if in.BuiltinTools != nil {
		v := append([]string{}, (*in.BuiltinTools)...)
		if v == nil {
			v = []string{}
		}
		out.BuiltinTools = &v
	}
	if in.Modules != nil {
		out.Modules = make(map[string]bool, len(in.Modules))
		for k, v := range in.Modules {
			out.Modules[k] = v
		}
	}
	return &out
}

func cloneUIConfig(in *SessionUIConfig) *SessionUIConfig {
	if in == nil {
		return nil
	}
	out := &SessionUIConfig{}
	if len(in.Surfaces) > 0 {
		out.Surfaces = append([]string(nil), in.Surfaces...)
	}
	return out
}

func normalizeApplicationPermissionMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "":
		return "", nil
	case control.ToolApprovalReadOnly, "ask", "dontask", "dont-ask", "plan":
		return control.ToolApprovalReadOnly, nil
	case control.ToolApprovalWorkspaceWrite, "auto":
		return control.ToolApprovalWorkspaceWrite, nil
	case control.ToolApprovalDangerFullAccess, "yolo", "bypasspermissions", "bypass-permissions":
		return control.ToolApprovalDangerFullAccess, nil
	default:
		return "", fmt.Errorf("unsupported permissionMode %q", mode)
	}
}

func normalizeApplicationConfig(cfg *SessionApplicationConfig) (*SessionApplicationConfig, error) {
	if cfg == nil {
		return nil, nil
	}
	out := cloneApplicationConfig(cfg)
	if out.SchemaVersion == 0 {
		out.SchemaVersion = ApplicationConfigSchemaVersion
	}
	if out.SchemaVersion != ApplicationConfigSchemaVersion {
		return nil, fmt.Errorf("unsupported applicationConfig schemaVersion %d", out.SchemaVersion)
	}
	out.Preset = strings.TrimSpace(out.Preset)
	mode, err := normalizeApplicationPermissionMode(out.PermissionMode)
	if err != nil {
		return nil, err
	}
	out.PermissionMode = mode
	for name := range out.Modules {
		known := false
		for _, knownName := range agentModules {
			if name == knownName {
				known = true
				break
			}
		}
		if !known {
			return nil, fmt.Errorf("unsupported module %q", name)
		}
	}
	return out, nil
}

func normalizeUIConfig(ui *SessionUIConfig) (*SessionUIConfig, error) {
	if ui == nil {
		return nil, nil
	}
	out := cloneUIConfig(ui)
	for _, surface := range out.Surfaces {
		if !stringInSlice(surface, agentUISurfaces) {
			return nil, fmt.Errorf("unsupported ui surface %q", surface)
		}
	}
	return out, nil
}

func stringInSlice(value string, list []string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func parseSessionNegotiationMeta(meta map[string]json.RawMessage) (*SessionApplicationConfig, *SessionUIConfig, error) {
	if len(meta) == 0 {
		return nil, nil, nil
	}
	raw, ok := meta["deepzora.com"]
	if !ok || len(raw) == 0 {
		return nil, nil, nil
	}
	var req sessionNegotiationRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, nil, fmt.Errorf("invalid _meta.deepzora.com: %w", err)
	}
	app, err := normalizeApplicationConfig(req.ApplicationConfig)
	if err != nil {
		return nil, nil, err
	}
	ui, err := normalizeUIConfig(req.UI)
	if err != nil {
		return nil, nil, err
	}
	return app, ui, nil
}

func validateRequiredClientCapabilities(caps ClientCapabilities) error {
	vendorRaw, ok := caps.Meta["deepzora.com"]
	if !ok {
		return nil
	}
	data, err := json.Marshal(vendorRaw)
	if err != nil {
		return nil
	}
	var req clientNegotiationCapabilities
	if err := json.Unmarshal(data, &req); err != nil {
		return nil
	}
	check := func(name string, cap *ClientRequiredCapability, supportedVersion int) error {
		if cap == nil || !cap.Required {
			return nil
		}
		if cap.SchemaVersion != 0 && cap.SchemaVersion != supportedVersion {
			return fmt.Errorf("required capability %s schemaVersion %d is unsupported (want %d)", name, cap.SchemaVersion, supportedVersion)
		}
		return nil
	}
	if err := check("applicationConfig", req.ApplicationConfig, ApplicationConfigSchemaVersion); err != nil {
		return err
	}
	if err := check("presets", req.Presets, PresetsSchemaVersion); err != nil {
		return err
	}
	if err := check("modules", req.Modules, ModulesSchemaVersion); err != nil {
		return err
	}
	if req.UI != nil && req.UI.Required {
		if req.UI.SchemaVersion != 0 && req.UI.SchemaVersion != UISchemaVersion {
			return fmt.Errorf("required capability ui schemaVersion %d is unsupported (want %d)", req.UI.SchemaVersion, UISchemaVersion)
		}
		for _, surface := range req.UI.Surfaces {
			if !stringInSlice(surface, agentUISurfaces) {
				return fmt.Errorf("required ui surface %q is unsupported", surface)
			}
		}
	}
	return nil
}

func applicationEqual(a, b *SessionApplicationConfig) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return reflect.DeepEqual(a, b)
}

// ModuleEnabled reports whether name is allowed by this application config.
// Absent module keys preserve the default enabled behavior.
func (c *SessionApplicationConfig) ModuleEnabled(name string) bool { return moduleAllowed(c, name) }

func moduleAllowed(cfg *SessionApplicationConfig, name string) bool {
	if cfg == nil || cfg.Modules == nil {
		return true
	}
	allowed, ok := cfg.Modules[name]
	return !ok || allowed
}

func permissionModeLimit(cfg *SessionApplicationConfig) string {
	if cfg == nil {
		return ""
	}
	return cfg.PermissionMode
}

func toolApprovalRank(mode string) int {
	switch normalizeACPToolApprovalMode(mode) {
	case control.ToolApprovalReadOnly:
		return 0
	case control.ToolApprovalWorkspaceWrite:
		return 1
	case control.ToolApprovalDangerFullAccess:
		return 2
	default:
		return 1
	}
}

func restrictToolApprovalMode(mode, limit string) string {
	mode = normalizeACPToolApprovalMode(mode)
	if limit == "" {
		return mode
	}
	if toolApprovalRank(mode) > toolApprovalRank(limit) {
		return normalizeACPToolApprovalMode(limit)
	}
	return mode
}

func toolApprovalWithinLimit(mode, limit string) bool {
	if limit == "" {
		return true
	}
	return toolApprovalRank(mode) <= toolApprovalRank(limit)
}

func uiAllowsExtensionSurface(ui *SessionUIConfig) bool {
	if ui == nil || len(ui.Surfaces) == 0 {
		return true
	}
	return stringInSlice("extension_surface", ui.Surfaces)
}

func negotiatedSessionMeta(app *SessionApplicationConfig, ui *SessionUIConfig) map[string]any {
	if app == nil && ui == nil {
		return nil
	}
	payload := map[string]any{}
	if app != nil {
		entry := map[string]any{"applied": true, "schemaVersion": app.SchemaVersion}
		if app.Preset != "" {
			entry["preset"] = app.Preset
		}
		if app.PermissionMode != "" {
			entry["permissionMode"] = app.PermissionMode
		}
		if app.ToolCeiling != nil {
			entry["toolCeiling"] = append([]string{}, (*app.ToolCeiling)...)
		}
		if app.BuiltinTools != nil {
			entry["builtinTools"] = append([]string{}, (*app.BuiltinTools)...)
		}
		if len(app.Modules) > 0 {
			modules := map[string]bool{}
			for k, v := range app.Modules {
				modules[k] = v
			}
			entry["modules"] = modules
		}
		payload["applicationConfig"] = entry
	}
	if ui != nil {
		payload["ui"] = map[string]any{"surfaces": append([]string{}, ui.Surfaces...)}
	}
	return map[string]any{"deepzora.com": payload}
}

// withToolApprovalConfigLimited reports only the permission modes the session
// application cap allows and clamps the current value into that range.
func withToolApprovalConfigLimited(state SessionConfigState, mode, limit string) SessionConfigState {
	mode = restrictToolApprovalMode(mode, limit)
	all := []SessionConfigSelectOption{
		{Value: control.ToolApprovalReadOnly, Name: "Read only", Description: "Read files; ask before writes and external side effects"},
		{Value: control.ToolApprovalWorkspaceWrite, Name: "Workspace access", Description: "Write inside the workspace and private session temp directory"},
		{Value: control.ToolApprovalDangerFullAccess, Name: "Full access", Description: "Skip ordinary prompts while explicit deny rules remain active"},
	}
	options := make([]SessionConfigSelectOption, 0, len(all))
	for _, option := range all {
		if toolApprovalWithinLimit(option.Value, limit) {
			options = append(options, option)
		}
	}
	option := SessionConfigOption{
		ID:           "tool_approval",
		Name:         "Permissions",
		Category:     "tool_approval",
		Type:         "select",
		CurrentValue: mode,
		Options:      options,
	}
	for i := range state.ConfigOptions {
		if normalizeConfigID(state.ConfigOptions[i].ID) == option.ID {
			state.ConfigOptions[i] = option
			return state
		}
	}
	state.ConfigOptions = append(state.ConfigOptions, option)
	return state
}

var _ = config.NormalizeToolApprovalMode
