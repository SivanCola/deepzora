package service

import (
	"errors"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/modules"
)

// ErrDesktopModuleDisabled is returned when a host API belongs to an optional
// module that is not installed or not enabled for this home.
var ErrDesktopModuleDisabled = errors.New("module is not installed or enabled")

func desktopConfigModules(cfg *config.Config) modules.Selection {
	return modules.Resolve(config.DeepzoraHomeDir(), cfg)
}

// ModuleView is one module's resolved availability for the active home. It is
// the read-only capability surface for the desktop shell and Rust workbench:
// installed modules are advertised separately from the static host contract.
type ModuleView struct {
	ID        string `json:"id"`
	Installed bool   `json:"installed"`
	Enabled   bool   `json:"enabled"`
	Source    string `json:"source"`
}

// Modules reports the preinstalled coding module and optional official module
// availability in stable module order. It never installs or enables a module.
func (a *App) Modules() []ModuleView {
	states := a.desktopModuleSelection().States()
	out := make([]ModuleView, 0, len(states))
	for _, state := range states {
		out = append(out, ModuleView{
			ID:        string(state.ID),
			Installed: state.Installed,
			Enabled:   state.Enabled,
			Source:    state.Source,
		})
	}
	return out
}

// desktopModuleSelection resolves module availability from the current home.
// Configuration read failures fall back to installed state plus legacy markers
// so the host never enables an uninstalled module.
func (a *App) desktopModuleSelection() modules.Selection {
	cfg, err := config.Load()
	if err != nil {
		return modules.Resolve(config.DeepzoraHomeDir(), nil)
	}
	return desktopConfigModules(cfg)
}

func (a *App) moduleResolver() func(*config.Config) *modules.Selection {
	return func(cfg *config.Config) *modules.Selection {
		selected := desktopConfigModules(cfg)
		return &selected
	}
}

func (a *App) desktopModuleEnabled(id modules.ID) bool {
	return a.desktopModuleSelection().Enabled(id)
}

// requireDesktopModule fails closed when an optional desktop module is not
// installed for this home or is narrowed off in configuration.
func (a *App) requireDesktopModule(id modules.ID) error {
	if !a.desktopModuleEnabled(id) {
		return ErrDesktopModuleDisabled
	}
	return nil
}

// requireTeamModule makes every direct desktop Team action fail closed when
// the optional Team module is missing or narrowed off in configuration.
func (a *App) requireTeamModule() error {
	return a.requireDesktopModule(modules.Team)
}

// requireBrowserModule gates every built-in browser host entry point.
func (a *App) requireBrowserModule() error {
	return a.requireDesktopModule(modules.Browser)
}

// requireSchedulerModule gates direct heartbeat task reads and writes.
func (a *App) requireSchedulerModule() error {
	return a.requireDesktopModule(modules.Scheduler)
}

// requireBotsModule gates direct message-channel host entry points; Bots shares
// Team identity and Selection.Enabled requires Team as well.
func (a *App) requireBotsModule() error {
	return a.requireDesktopModule(modules.Bots)
}

// startModuleBackgroundServices starts only background tasks owned by
// installed and enabled modules: ordinary scheduled tasks require scheduler,
// the team host requires team, and bot channels require bots (and the shared
// team member identity).
func (a *App) startModuleBackgroundServices(sel modules.Selection) {
	if a.localWeb {
		return
	}
	if sel.SchedulerEnabled() {
		a.heartbeat.Start()
	}
	if sel.TeamEnabled() {
		a.startTeamHost()
	}
	if sel.BotsEnabled() {
		a.goSafe("restoreBotChannels", a.restoreEnabledBotChannels)
	}
}
