package service

import (
	"path/filepath"
	"sync"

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

// desktopInstanceMaskPolicy scopes value masking to this desktop instance's
// host-owned credential namespaces. Process subprocess flags are irrelevant to
// masking, so this works before any config file is loaded.
func desktopInstanceMaskPolicy() *secrets.Policy {
	policy := secrets.NewPolicy(false, false, nil)
	policy.AddHostSecretPaths(desktopInstanceHostSecretPaths()...)
	return policy
}

type appSecretMask struct {
	once   sync.Once
	policy *secrets.Policy
}

func (m *appSecretMask) get() *secrets.Policy {
	m.once.Do(func() { m.policy = desktopInstanceMaskPolicy() })
	return m.policy
}

func (a *App) secretMaskPolicy() *secrets.Policy {
	if a == nil {
		return desktopInstanceMaskPolicy()
	}
	return a.secretMaskState.get()
}

func (a *App) secretMask() *secrets.Mask {
	return secrets.MaskerFor(a.secretMaskPolicy())
}

// eventMaskFor keeps legacy unit fixtures that construct no App on the
// process-wide mask while production events use the desktop instance policy.
func eventMaskFor(app *App) *secrets.Mask {
	if app == nil {
		return secrets.Masker()
	}
	return app.secretMask()
}

func (a *App) redactError(err error) string {
	return secrets.RedactErrorFor(a.secretMaskPolicy(), err)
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
	_ = a.secretMask()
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
