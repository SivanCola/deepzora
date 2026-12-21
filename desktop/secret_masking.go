package service

import (
	"path/filepath"
	"sync"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/secrets"
)

// desktopInstanceHostSecretPaths protects the legacy bot channels namespace so
// existing credentials remain masked after the feature is removed.
func desktopInstanceHostSecretPaths() []string {
	return []string{filepath.Join(config.DeepzoraHomeDir(), "bot-channels")}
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

func eventMaskFor(app *App) *secrets.Mask {
	if app == nil {
		return secrets.Masker()
	}
	return app.secretMask()
}

func (a *App) redactError(err error) string {
	return secrets.RedactErrorFor(a.secretMaskPolicy(), err)
}
