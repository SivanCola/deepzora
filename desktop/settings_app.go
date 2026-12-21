package service

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/provider"
)

type PermissionsView struct {
	Mode  string   `json:"mode"`
	Allow []string `json:"allow"`
	Ask   []string `json:"ask"`
	Deny  []string `json:"deny"`
}

type NetworkProxyView struct {
	Type     string `json:"type"`
	Server   string `json:"server"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type NetworkView struct {
	ProxyMode string           `json:"proxyMode"`
	ProxyURL  string           `json:"proxyUrl"`
	NoProxy   string           `json:"noProxy"`
	Proxy     NetworkProxyView `json:"proxy"`
}

type AgentView struct {
	Temperature            float64 `json:"temperature"`
	MaxSubagentDepth       int     `json:"maxSubagentDepth"`
	MaxSubagentConcurrency int     `json:"maxSubagentConcurrency"`
	MaxParallelWriters     int     `json:"maxParallelWriters"`
	SystemPrompt           string  `json:"systemPrompt"`
	ReasoningLanguage      string  `json:"reasoningLanguage"`
	CompactRatio           float64 `json:"compactRatio,omitempty"`
	EffectiveCompactRatio  float64 `json:"effectiveCompactRatio,omitempty"`
	CompactRatioOverridden bool    `json:"compactRatioOverridden,omitempty"`
}

// SettingsView is the whole Settings panel payload.
type SettingsView struct {
	ModelSettingsFingerprint string               `json:"modelSettingsFingerprint"`
	DefaultModel             string               `json:"defaultModel"`
	PlannerModel             string               `json:"plannerModel"`
	VisionModel              string               `json:"visionModel"`
	WebSearchModel           string               `json:"webSearchModel"`
	WebSearchModels          []string             `json:"webSearchModels"`
	WebSearchModelStatus     string               `json:"webSearchModelStatus"`
	WebSearchModelReason     string               `json:"webSearchModelReason"`
	EffectiveWebSearchModel  string               `json:"effectiveWebSearchModel"`
	WebSearchModelOverridden bool                 `json:"webSearchModelOverridden"`
	SubagentModel            string               `json:"subagentModel"`
	SubagentEffort           string               `json:"subagentEffort"`
	Providers                []ProviderView       `json:"providers"`
	OfficialProviders        []ProviderView       `json:"officialProviders"`
	ProviderPresets          []ProviderPresetView `json:"providerPresets"`
	Permissions              PermissionsView      `json:"permissions"`
	Sandbox                  SandboxView          `json:"sandbox"`
	Network                  NetworkView          `json:"network"`
	Agent                    AgentView            `json:"agent"`
	DesktopLanguage          string               `json:"desktopLanguage"`
	DesktopCurrency          string               `json:"desktopCurrency"`
	DesktopLayoutStyle       string               `json:"desktopLayoutStyle"`
	DesktopTheme             string               `json:"desktopTheme"`
	DesktopThemeStyle        string               `json:"desktopThemeStyle"`
	DesktopTerminalTheme     string               `json:"desktopTerminalTheme,omitempty"`
	CloseBehavior            string               `json:"closeBehavior"`
	SessionExperience        string               `json:"sessionExperience"`
	StatusBarStyle           string               `json:"statusBarStyle"`
	StatusBarItems           []string             `json:"statusBarItems"`
	DefaultToolApprovalMode  string               `json:"defaultToolApprovalMode"`

	CheckUpdates      bool   `json:"checkUpdates"`
	UpdaterEnabled    bool   `json:"updaterEnabled"`
	UpdateChannel     string `json:"updateChannel"`
	Telemetry         bool   `json:"telemetry"`
	Metrics           bool   `json:"metrics"`
	ConversationWidth string `json:"conversationWidth,omitempty"`
	ConfigPath        string `json:"configPath"`
	// ShadowedByPath is the workspace deepzora.toml that outranks the file this
	// panel writes, so an edit here can be overridden with nothing on screen to
	// explain it (#4333). Empty when the panel's file is the one in effect.
	ShadowedByPath string `json:"shadowedByPath,omitempty"`
	// ProviderKinds lists the provider implementations the kernel actually
	// registered (provider.Kinds()), so the editor's "kind" picker offers only
	// kinds that resolve — selecting an unregistered one would fail the rebuild.
	ProviderKinds []string `json:"providerKinds"`
	// AutoApproveTools is the live YOLO/full-access state (runtime-only, not from
	// config), so the panel's toggle reflects whether tool approvals are currently
	// being skipped this session.
	AutoApproveTools bool `json:"autoApproveTools"`
}

// shadowingConfigPath returns the config file that outranks writePath for the
// workspace at root, or "" when writePath is the one in effect. A project
// deepzora.toml beats the user config, so settings written here would otherwise
// look ignored (#4333).
func shadowingConfigPath(writePath, root string) string {
	effective := config.SourcePathForRoot(root)
	if effective == "" || samePath(effective, writePath) {
		return ""
	}
	if abs, err := filepath.Abs(effective); err == nil {
		return abs
	}
	return effective
}

func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return a == b
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(absA), filepath.Clean(absB))
	}
	return filepath.Clean(absA) == filepath.Clean(absB)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilStringMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func nonNilAnyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// DesktopStartupSettings returns startup chrome preferences without provider/key state.
func (a *App) DesktopStartupSettings() (view DesktopStartupSettingsView) {
	revision := a.nextConfigLoadWarningsRevision()
	defer func() { view.ConfigWarningsRevision = revision }()
	// First paint needs workspace defaults and warnings. Let runtime setup
	// resolve provider credentials when it actually needs them.
	if cfg, err := config.LoadForRootWithoutCredentialsReadOnly(a.activeWorkspaceRoot()); err == nil {
		view = desktopStartupSettingsFromConfig(cfg)
		view.ConfigWarnings = cfg.LoadWarnings()
		view.ConfigPath = config.UserConfigPath()
		return view
	}
	cfg, path, err := a.loadDesktopUserConfigForView()
	if err != nil {
		view = desktopStartupSettingsFromConfig(nil)
		view.ConfigWarnings = []string{
			"user configuration could not be loaded; using built-in defaults. Run: deepzora doctor repair",
		}
		view.ConfigPath = config.UserConfigPath()
		return view
	}
	view = desktopStartupSettingsFromConfig(cfg)
	view.ConfigPath = path
	return view
}

// OpenUserConfigPath reveals the user config file in the system file manager.
func (a *App) OpenUserConfigPath() error {
	path := config.UserConfigPath()
	if path == "" {
		return fmt.Errorf("user config path is unavailable")
	}
	// Reveal the parent directory when the file does not exist yet so the user
	// can still find where config.toml should live.
	if _, err := os.Stat(path); err != nil {
		return a.RevealPath(filepath.Dir(path))
	}
	return a.RevealPath(path)
}

// ReloadUserConfig reloads configuration for the active workspace after the
// user fixes a broken file. Non-fatal load warnings remain visible when present.
func (a *App) ReloadUserConfig() (DesktopStartupSettingsView, error) {
	return a.DesktopStartupSettings(), nil
}

// Settings returns the current configuration for the Settings panel.
func (a *App) Settings() SettingsView {
	cfg, cfgPath, err := a.loadDesktopUserConfigForView()
	if err != nil {
		return a.defaultSettingsView()
	}
	root := a.activeWorkspaceRoot()
	writeRoots := cfg.WriteRootsForRoot(root)
	effectiveWorkspaceRoot := ""
	if len(writeRoots) > 0 {
		effectiveWorkspaceRoot = writeRoots[0]
	}
	ctrl := a.activeCtrl()
	v := SettingsView{
		ModelSettingsFingerprint: modelSettingsEditFingerprint(cfg),
		DefaultModel:             cfg.DefaultModel,
		PlannerModel:             cfg.Agent.PlannerModel,
		VisionModel:              cfg.Agent.VisionModel,
		WebSearchModel:           cfg.Agent.WebSearchModel,
		WebSearchModels:          []string{},
		SubagentModel:            cfg.Agent.SubagentModel,
		SubagentEffort:           cfg.Agent.SubagentEffort,
		Providers:                []ProviderView{},
		OfficialProviders:        []ProviderView{},
		ProviderPresets:          []ProviderPresetView{},
		Permissions: PermissionsView{
			Mode:  orDefault(cfg.Permissions.Mode, "ask"),
			Allow: nonNil(cfg.Permissions.Allow),
			Ask:   nonNil(cfg.Permissions.Ask),
			Deny:  nonNil(cfg.Permissions.Deny),
		},
		Sandbox: a.sandboxViewFor(cfg, ctrl, writeRoots, effectiveWorkspaceRoot),
		Network: NetworkView{
			ProxyMode: cfg.NetworkProxyMode(),
			ProxyURL:  cfg.Network.ProxyURL,
			NoProxy:   cfg.Network.NoProxy,
			Proxy: NetworkProxyView{
				Type:     orDefault(cfg.Network.Proxy.Type, "socks5"),
				Server:   cfg.Network.Proxy.Server,
				Port:     cfg.Network.Proxy.Port,
				Username: cfg.Network.Proxy.Username,
				Password: cfg.Network.Proxy.Password,
			},
		},
		Agent: AgentView{
			Temperature:            cfg.Agent.Temperature,
			MaxSubagentDepth:       desktopMaxSubagentDepth(cfg.Agent.MaxSubagentDepth),
			MaxSubagentConcurrency: desktopSubagentConcurrency(cfg.Agent.MaxSubagentConcurrency),
			MaxParallelWriters:     desktopParallelWriters(cfg.Agent.MaxParallelWriters, cfg.Agent.MaxSubagentConcurrency),
			SystemPrompt:           cfg.Agent.SystemPrompt,
			ReasoningLanguage:      cfg.ReasoningLanguage(),
			CompactRatio:           cfg.Agent.CompactRatio,
			EffectiveCompactRatio:  cfg.Agent.CompactRatio,
		},
		DesktopLanguage:         cfg.DesktopLanguage(),
		DesktopCurrency:         cfg.DisplayCurrencyPref(),
		DesktopLayoutStyle:      cfg.DesktopLayoutStyle(),
		DesktopTheme:            cfg.DesktopTheme(),
		DesktopThemeStyle:       cfg.DesktopThemeStyle(),
		DesktopTerminalTheme:    cfg.DesktopTerminalTheme(),
		CloseBehavior:           cfg.DesktopCloseBehavior(),
		SessionExperience:       cfg.DesktopSessionExperience(),
		StatusBarStyle:          cfg.DesktopStatusBarStyle(),
		StatusBarItems:          cfg.DesktopStatusBarItems(),
		DefaultToolApprovalMode: cfg.DesktopDefaultToolApprovalMode(),
		CheckUpdates:            cfg.DesktopCheckUpdates(),
		UpdaterEnabled:          desktopUpdaterEnabled(),
		UpdateChannel:           cfg.DesktopUpdateChannel(),
		Telemetry:               cfg.DesktopTelemetry(),
		Metrics:                 cfg.DesktopMetrics(),
		ConversationWidth:       cfg.DesktopConversationWidth(),
		ConfigPath:              cfgPath,
		ShadowedByPath:          shadowingConfigPath(cfgPath, root),
		ProviderKinds:           nonNil(provider.Kinds()),
		AutoApproveTools:        ctrl != nil && ctrl.AutoApproveTools(),
	}
	if ctrl != nil {
		if effective := ctrl.CompactRatio(); effective > 0 {
			v.Agent.EffectiveCompactRatio = effective
			v.Agent.CompactRatioOverridden = math.Abs(effective-v.Agent.CompactRatio) > 0.0001
		}
	}
	a.populateWebSearchSettings(&v, cfg, root)
	added := providerAccessSet(cfg.Desktop.ProviderAccess)
	resolver := config.NewCredentialResolverForRoot(root)
	credentialsRevision := providerCredentialsRevision()
	v.OfficialProviders = officialProviderViewsForRootWithResolver(officialProviderAddedSet(cfg), root, resolver)
	v.ProviderPresets = providerPresetViewsForRootWithResolver(cfg, root, resolver)
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		providerView := providerViewFromEntryForRootWithResolverAndCredentials(*p, isOfficialBuiltInProvider(*p), added[p.Name], root, resolver, credentialsRevision)
		v.Providers = append(v.Providers, providerView)
	}
	return v
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// loadDesktopUserConfigForEdit loads the user config for a write path. Pending
// legacy migrations are assembled in memory and reach disk through the locked
// user-config save, never by rewriting a project file as a side effect.
//
// Contract: the caller must already hold config.LockUserConfigEdits() across
// its whole load→mutate→SaveTo cycle, so the migration write-back cannot race
// other in-process config editors. This helper must never acquire that lock
// itself: applyConfigChange/applyConfigOnly (and every other caller) invoke it
// with the lock held, so an inner acquire would self-deadlock. Read-only
// callers must use loadDesktopUserConfigForView (or its WithCredentials
// variant), which never writes to disk.
func (a *App) loadDesktopUserConfigForEdit() (*config.Config, string, error) {
	return a.loadDesktopUserConfigForEditForRoot(a.activeWorkspaceRoot())
}

// loadDesktopUserConfigForEditForRoot reads the user config alone. A
// workspace's deepzora.toml is never adopted into it: that file arrives with a
// checkout, and copying it would turn its sandbox and permission values
// into the user's own.
func (a *App) loadDesktopUserConfigForEditForRoot(_ string) (*config.Config, string, error) {
	userPath := config.UserConfigPath()
	if userPath == "" {
		return nil, "", fmt.Errorf("cannot resolve user config directory")
	}
	cfg, err := config.LoadForEditReadOnlyStrict(userPath)
	if err != nil {
		return nil, "", err
	}
	return cfg, userPath, nil
}

// loadDesktopUserConfigForView loads the user config for read-only callers.
// Contract: it never writes to disk, so it is safe without
// config.LockUserConfigEdits(). Legacy migrations (provider-access normalize,
// legacy config merge) are applied to the returned copy in memory only;
// the on-disk file migrates the first time a locked write path runs
// loadDesktopUserConfigForEdit. Credentials (Deepzora global .env) are not
// loaded here.
func (a *App) loadDesktopUserConfigForView() (*config.Config, string, error) {
	return a.loadDesktopUserConfigForViewForRoot(a.activeWorkspaceRoot())
}

func (a *App) loadDesktopUserConfigForViewForRoot(root string) (*config.Config, string, error) {
	return a.loadDesktopUserConfigReadOnlyForRoot(root, config.LoadForEditWithoutCredentialsReadOnlyStrict)
}

// loadDesktopUserConfigReadOnlyForRoot is the shared pure-read loader behind
// the View variants: the user config alone, never written to.
func (a *App) loadDesktopUserConfigReadOnlyForRoot(_ string, load func(string) (*config.Config, error)) (*config.Config, string, error) {
	userPath := config.UserConfigPath()
	if userPath == "" {
		return nil, "", fmt.Errorf("cannot resolve user config directory")
	}
	cfg, err := load(userPath)
	if err != nil {
		return nil, "", err
	}
	return cfg, userPath, nil
}

func (a *App) activeWorkspaceRoot() string {
	tab := a.activeTab()
	if tab != nil {

		if strings.TrimSpace(tab.WorkspaceRoot) != "" {
			return tab.WorkspaceRoot
		}
	}
	return "."
}
