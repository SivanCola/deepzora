package service

import (
	"path/filepath"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/team"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

// desktopInstanceHostSecretPaths lists the host-owned credential namespaces a
// desktop engine instance must protect. They are passed through boot.Options
// so independent engines never share a process-wide secrets registry.
func desktopInstanceHostSecretPaths() []string {
	slots := config.DefaultTeamSecretSlots()
	store := desktopTeamStore()
	return []string{
		slots.Dir,
		filepath.Join(store.Dir, teamroster.SecretFile),
		filepath.Join(config.DeepzoraHomeDir(), "bot-channels"),
	}
}

func desktopSecretPolicy(cfg *config.Config) *secrets.Policy {
	if cfg == nil {
		return nil
	}
	policy := secrets.NewPolicy(cfg.Secrets.FilterSubprocessEnv, cfg.Secrets.ProtectSensitiveFiles, cfg.CredentialEnvNames())
	policy.CredentialPath = config.UserCredentialsPath()
	policy.AddHostSecretPaths(desktopInstanceHostSecretPaths()...)
	return policy
}

func (a *App) ensureTeamSecretMasking() {
	a.teamState.mu.Lock()
	defer a.teamState.mu.Unlock()
	if a.teamState.releaseMasking != nil || a.teamState.closing {
		return
	}
	slots := a.teamSecretSlots()
	store := desktopTeamStore()
	releaseTeam := team.InstallSecretValues(store, slots)
	releaseBots := a.botStore().InstallSecretValues()
	a.teamState.releaseMasking = func() { releaseTeam(); releaseBots() }
	_ = secrets.Masker()
}
func (a *App) releaseTeamSecretMasking() {
	a.teamState.mu.Lock()
	release := a.teamState.releaseMasking
	a.teamState.releaseMasking = nil
	a.teamState.mu.Unlock()
	if release != nil {
		release()
	}
}
