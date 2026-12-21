package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/netclient"
)

func providerModelCatalogFingerprint(p config.ProviderEntry) string {
	return providerModelCatalogFingerprintForCredentials(p, providerCredentialsRevision())
}

func providerModelCatalogFingerprintForCredentials(p config.ProviderEntry, credentialsRevision string) string {
	// This token crosses the bridge boundary, so key the digest instead of exposing
	// a reusable hash of header or credential-store metadata to the frontend.
	h := hmac.New(sha256.New, providerStateFingerprintKey)
	write := func(value string) {
		_, _ = fmt.Fprintf(h, "%d:", len(value))
		_, _ = h.Write([]byte(value))
	}
	write("provider-model-catalog-v1")
	write("name")
	write(p.Name)
	write("kind")
	write(p.Kind)
	write("base_url")
	write(p.BaseURL)
	write("models_url")
	write(p.ModelsURL)
	write(p.RequestURL)
	write(fmt.Sprintf("%t", p.NoProxy))
	write("api_key_env")
	write(p.APIKeyEnv)
	write("credentials_revision")
	write(credentialsRevision)
	write("auth_header")
	write(fmt.Sprintf("%t", p.AuthHeader))
	keys := make([]string, 0, len(p.Headers))
	for key := range p.Headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	write("headers")
	write(fmt.Sprintf("%d", len(keys)))
	for _, key := range keys {
		write(key)
		write(p.Headers[key])
	}
	write("model")
	write(p.Model)
	write("models")
	write(fmt.Sprintf("%d", len(p.Models)))
	for _, model := range p.Models {
		write(model)
	}
	write("default")
	write(p.Default)
	write("vision")
	write(fmt.Sprintf("%t", p.Vision))
	write("vision_models")
	write(fmt.Sprintf("%d", len(p.VisionModels)))
	for _, model := range p.VisionModels {
		write(model)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func providerModelOverridesForCatalog(overrides map[string]config.ProviderModelOverride, models []string) map[string]config.ProviderModelOverride {
	if len(overrides) == 0 {
		return nil
	}
	allowed := make(map[string]bool, len(models))
	for _, model := range models {
		allowed[model] = true
	}
	filtered := make(map[string]config.ProviderModelOverride, len(overrides))
	for model, override := range overrides {
		if allowed[model] {
			filtered[model] = override
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	return filtered
}

func applyProviderModelCatalogUpdate(c *config.Config, update ProviderModelCatalogUpdate, credentialsRevision string) (bool, error) {
	if c == nil {
		return false, fmt.Errorf("config is nil")
	}
	current, ok := c.Provider(strings.TrimSpace(update.Name))
	if !ok || strings.TrimSpace(update.ExpectedFingerprint) == "" ||
		providerModelCatalogFingerprintForCredentials(*current, credentialsRevision) != strings.TrimSpace(update.ExpectedFingerprint) {
		return false, nil
	}
	models := chatProviderModels(update.Models)
	if len(models) == 0 {
		return false, fmt.Errorf("provider %q model catalog is empty", update.Name)
	}

	next := *current
	next.Model = models[0]
	next.Models = models
	next.Default = ""
	if len(models) > 1 {
		next.Default = providerDefaultForModels(update.Default, models)
	}
	next.Vision = false
	next.VisionModels = nil

	next.ModelOverrides = providerModelOverridesForCatalog(next.ModelOverrides, models)
	if config.ProviderEntriesConfigEqual(*current, next) {
		return false, nil
	}
	if err := c.UpsertProvider(next); err != nil {
		return false, err
	}
	return true, nil
}

// SaveProviderModelCatalogs applies only model-catalog fields. Each update is
// compared against the provider snapshot that launched discovery while the
// config edit lock is held, so an older async completion cannot overwrite newer
// provider edits. Stale updates are skipped rather than treated as failures.
func (a *App) SaveProviderModelCatalogs(updates []ProviderModelCatalogUpdate) ([]string, error) {
	if len(updates) == 0 {
		return []string{}, nil
	}
	applied := make([]string, 0, len(updates))
	if err := func() error {
		unlock := config.LockUserConfigEdits()
		defer unlock()
		cfg, path, err := a.loadDesktopUserConfigForEdit()
		if err != nil {
			return err
		}
		observedCredentialsRevision := providerCredentialsRevision()
		if a.providerCatalogBeforeCredentialLockHook != nil {
			a.providerCatalogBeforeCredentialLockHook(observedCredentialsRevision)
		}
		unlockCredentials, err := config.LockUserCredentialEdits()
		if err != nil {
			return err
		}
		defer unlockCredentials()
		// Re-read while holding the same lock as every Deepzora credential
		// writer, then keep that lock through the config commit. A rotation that
		// won the race therefore invalidates the request fingerprint.
		credentialsRevision := providerCredentialsRevision()
		baseline := cfg.ModelSettingsBaseline()
		for _, update := range updates {
			changed, err := applyProviderModelCatalogUpdate(cfg, update, credentialsRevision)
			if err != nil {
				return err
			}
			if changed {
				applied = append(applied, strings.TrimSpace(update.Name))
			}
		}
		if len(applied) == 0 {
			return nil
		}
		return cfg.SaveModelSettingsTo(path, baseline)
	}(); err != nil {
		return []string{}, err
	}
	if len(applied) == 0 {
		return applied, nil
	}
	a.modelSettingsSaved("provider model catalogs")
	return applied, nil
}

// FetchProviderModelCatalog probes the provider's OpenAI-compatible model-list
// endpoint and returns the available model IDs. This is a settings-only helper:
// it never touches chat request serialization or provider-visible prompt data.
// The probe rides the configured network proxy so a broken proxy path fails
// here, at setup time, instead of succeeding and stalling chat later (#9560).
func (a *App) FetchProviderModelCatalog(p ProviderView) ([]ProviderModelCapabilityView, error) {
	return a.FetchProviderModelCatalogDraft(p, "")
}

// networkProxySpecForRoot resolves the effective proxy policy chat requests use
// for this workspace. The load includes project deepzora.toml and project .env
// expansion but never pins provider credentials into the process environment.
// A missing or unreadable config falls back to the default policy rather than
// blocking model discovery.
func (a *App) networkProxySpecForRoot(root string) netclient.ProxySpec {
	cfg, err := config.LoadForRootWithoutCredentialsReadOnly(root)
	if err != nil || cfg == nil {
		return netclient.ProxySpec{}
	}
	return cfg.NetworkProxySpec()
}

// withProbeDirectHost mirrors the runtime's per-provider no_proxy bypass for the
// unsaved editor state: when the edited provider is marked no_proxy, its
// endpoint must also be probed directly. Custom proxy mode wins over provider
// no_proxy, matching NetworkProxySpec's behavior.
func withProbeDirectHost(spec netclient.ProxySpec, baseURL string, noProxy bool) netclient.ProxySpec {
	if !noProxy || netclient.NormalizeMode(spec.Mode) == netclient.ModeCustom {
		return spec
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return spec
	}
	host := u.Hostname()
	if host == "" || slices.Contains(spec.DirectHosts, host) {
		return spec
	}
	spec.DirectHosts = append([]string{host}, spec.DirectHosts...)
	return spec
}

// FetchAllProviderModelCatalogs preserves model metadata. Failed providers are omitted so callers
// can retry them through the single-provider path.
func (a *App) FetchAllProviderModelCatalogs(providers []ProviderView) map[string][]ProviderModelCapabilityView {
	results := make(map[string][]ProviderModelCapabilityView, len(providers))
	var mu sync.Mutex
	g, ctx := errgroup.WithContext(a.reqCtx())
	sem := make(chan struct{}, 4)
	for _, p := range providers {
		g.Go(func() error {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return ctx.Err()
			}
			defer func() { <-sem }()
			catalog, err := a.FetchProviderModelCatalog(p)
			if err != nil {
				return nil
			}
			mu.Lock()
			if catalog == nil {
				catalog = []ProviderModelCapabilityView{}
			}
			results[p.Name] = catalog
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait()
	return results
}
