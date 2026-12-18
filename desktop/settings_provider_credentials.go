package service

import (
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
)

func providerCredentialsRevision() string {
	return config.CredentialStoreRevision()
}

var providerStateFingerprintKey = func() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic(fmt.Sprintf("initialize provider state fingerprint key: %v", err))
	}
	return key
}()

// SaveProviderWithKey saves a custom provider and its credential as one settings
// transaction, then rebuilds once after both are visible to the runtime.
func (a *App) SaveProviderWithKey(p ProviderView, key string) (string, error) {
	return a.applyModelConfigChangeWithWarning("provider", func(c *config.Config) error {
		if err := saveProviderConfig(c, p); err != nil {
			return err
		}
		env, err := c.StageModelCredentialLocked(key)
		if err != nil {
			return err
		}
		for i := range c.Providers {
			if c.Providers[i].Name == p.Name {
				c.Providers[i].APIKeyEnv = env
			}
		}
		return nil
	})
}

// SetProviderKey writes a secret to Deepzora's global .env under the given
// env-var name (the one a provider's api_key_env points at) and rebuilds so it
// resolves immediately.
func (a *App) SetProviderKey(apiKeyEnv, value string) (string, error) {
	apiKeyEnv = strings.TrimSpace(apiKeyEnv)
	if apiKeyEnv == "" {
		return "", fmt.Errorf("this provider has no api_key_env set")
	}
	return a.applyModelConfigChangeWithWarning("provider key", func(c *config.Config) error {
		names := []string{}
		for _, p := range c.Providers {
			if p.APIKeyEnv == apiKeyEnv {
				names = append(names, p.Name)
			}
		}
		if len(names) == 0 {
			return fmt.Errorf("no connection uses this credential; edit the connection instead")
		}
		env, err := c.StageModelCredentialLocked(value)
		if err != nil {
			return err
		}
		for i := range c.Providers {
			if c.Providers[i].APIKeyEnv == apiKeyEnv {
				c.Providers[i].APIKeyEnv = env
				addProviderAccess(c, c.Providers[i].Name)
			}
		}
		return nil
	})
}

// SaveProviderKey writes a provider secret without rebuilding the chat runtime.
// It is used by settings probes that need credentials only for a model-list
// request; explicit "save key" actions still call SetProviderKey.
func (a *App) SaveProviderKey(apiKeyEnv, value string) (string, error) {
	if strings.TrimSpace(apiKeyEnv) == "" {
		return "", fmt.Errorf("this provider has no api_key_env set")
	}
	return a.SetProviderKey(apiKeyEnv, value)
}

// ClearProviderKey removes a provider secret from Deepzora's global .env
// and rebuilds so the provider immediately becomes unauthenticated.
func (a *App) ClearProviderKey(apiKeyEnv string) error {
	_, err := a.SetProviderKey(apiKeyEnv, "")
	return err
}

// SetConnectionKey detaches a legacy shared credential before updating this connection.
// Empty values disable authentication for this connection without deleting another key.
func (a *App) SetConnectionKey(name, value string) (string, error) {
	return a.applyModelConfigChangeWithWarning("provider key", func(c *config.Config) error { return setConnectionCredentialConfig(c, name, value) })
}
