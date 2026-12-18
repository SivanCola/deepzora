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
