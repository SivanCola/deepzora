package service

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/provider"
)

func providerPresetViewsForRootWithResolver(cfg *config.Config, root string, resolver *config.CredentialResolver) []ProviderPresetView {
	if cfg == nil {
		cfg = &config.Config{}
	}
	if resolver == nil {
		resolver = config.NewCredentialResolverForRoot(root)
	}
	presets := config.CuratedProviderPresets()
	out := make([]ProviderPresetView, 0, len(presets))
	for _, preset := range presets {
		keyEnv := strings.TrimSpace(preset.KeyEnv)
		names := make([]string, 0, len(preset.Entries))
		models := make([]string, 0)
		modelSeen := map[string]bool{}
		requiresKey := false
		credentialRefs := map[string]bool{}
		for _, entry := range preset.Entries {
			if existing, ok := cfg.Provider(entry.Name); ok && (providerEntryCoreMatches(*existing, entry) || providerEntryBelongsToPreset(*existing, preset, entry)) {
				entry.APIKeyEnv = existing.APIKeyEnv
			}
			credentialRefs[entry.APIKeyEnv] = entry.RequiresAPIKey()
			if keyEnv == "" {
				keyEnv = strings.TrimSpace(entry.APIKeyEnv)
			}
			if entry.RequiresAPIKey() {
				requiresKey = true
			}
			name := strings.TrimSpace(entry.Name)
			if name != "" {
				names = append(names, name)
			}
			for _, model := range chatProviderModels(entry.ChatModelList()) {
				if modelSeen[model] {
					continue
				}
				modelSeen[model] = true
				models = append(models, model)
			}
		}
		key := config.CredentialResolution{}
		keysSet, configured := true, true
		for _, entry := range preset.Entries {
			if existing, ok := cfg.Provider(entry.Name); ok && (providerEntryCoreMatches(*existing, entry) || providerEntryBelongsToPreset(*existing, preset, entry)) {
				keyEnv = existing.APIKeyEnv
				break
			}
		}
		if keyEnv != "" {
			key = resolver.ResolveGlobalFirst(keyEnv)
		}
		for env, required := range credentialRefs {
			resolution := resolver.ResolveGlobalFirst(env)
			keysSet = keysSet && resolution.Set
			configured = configured && (!required || resolution.Set)
		}
		status, statusNames, missingNames := classifyProviderPresetStatus(cfg, preset)
		added := status == providerPresetStatusInstalled || status == providerPresetStatusInstalledModified || status == providerPresetStatusNameConflict
		out = append(out, ProviderPresetView{
			ID:                   preset.ID,
			Catalog:              config.CatalogForProviderPreset(preset),
			Label:                preset.Label,
			Description:          preset.Description,
			KeyEnv:               keyEnv,
			Recommended:          preset.Recommended,
			BillingMode:          preset.BillingMode,
			DisplayGroup:         preset.DisplayGroup,
			DisplaySection:       preset.DisplaySection,
			DisplayTier:          preset.DisplayTier,
			RouteKind:            preset.RouteKind,
			Optional:             preset.Optional,
			DisplayOrder:         preset.DisplayOrder,
			ProviderNames:        nonNil(names),
			Models:               nonNil(models),
			Added:                added,
			Status:               status,
			StatusProviderNames:  nonNil(statusNames),
			MissingProviderNames: nonNil(missingNames),
			KeySet:               keysSet,
			RequiresKey:          requiresKey,
			Configured:           configured,
			KeySource:            key.Source.Label,
			KeySourcePath:        key.Source.Path,
		})
	}
	return out
}

func classifyProviderPresetStatus(cfg *config.Config, preset config.ProviderPreset) (string, []string, []string) {
	if cfg == nil {
		return providerPresetStatusAvailable, nil, nil
	}
	installed := make([]string, 0)
	missing := make([]string, 0)
	modified := make([]string, 0)
	conflicts := make([]string, 0)
	similar := make([]string, 0)
	presetID := strings.TrimSpace(preset.ID)
	for _, entry := range preset.Entries {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			continue
		}
		existing, ok := cfg.Provider(name)
		if !ok {
			missing = append(missing, name)
			continue
		}
		if providerEntryCoreMatches(*existing, entry) {
			installed = append(installed, name)
		} else if providerEntryBelongsToPreset(*existing, preset, entry) {
			modified = append(modified, name)
		} else {
			conflicts = append(conflicts, name)
		}
	}
	if len(conflicts) > 0 {
		return providerPresetStatusNameConflict, uniqueNonEmptyStrings(conflicts), uniqueNonEmptyStrings(missing)
	}
	if len(modified) > 0 {
		return providerPresetStatusInstalledModified, uniqueNonEmptyStrings(modified), uniqueNonEmptyStrings(missing)
	}
	if len(installed) > 0 && len(missing) > 0 {
		return providerPresetStatusPartial, uniqueNonEmptyStrings(installed), uniqueNonEmptyStrings(missing)
	}
	if len(installed) > 0 {
		return providerPresetStatusInstalled, uniqueNonEmptyStrings(installed), nil
	}
	for i := range cfg.Providers {
		existing := cfg.Providers[i]
		existingName := strings.TrimSpace(existing.Name)
		if existingName == "" {
			continue
		}
		for _, entry := range preset.Entries {
			if existingName == strings.TrimSpace(entry.Name) {
				continue
			}
			if providerEntrySimilarToPreset(existing, entry, presetID) {
				similar = append(similar, existingName)
				break
			}
		}
	}
	if len(similar) > 0 {
		return providerPresetStatusSimilarExisting, uniqueNonEmptyStrings(similar), nil
	}
	return providerPresetStatusAvailable, nil, nil
}

func providerEntrySimilarToPreset(existing, preset config.ProviderEntry, presetID string) bool {
	if providerEntryUsesPresetID(existing, presetID) {
		return true
	}
	return providerEntryCoreMatches(existing, preset)
}

func providerEntryUsesPresetID(existing config.ProviderEntry, presetID string) bool {
	presetID = strings.TrimSpace(presetID)
	return presetID != "" && strings.TrimSpace(existing.PresetID) == presetID
}

func providerEntryBelongsToPreset(existing config.ProviderEntry, preset config.ProviderPreset, entry config.ProviderEntry) bool {
	if providerEntryUsesPresetID(existing, preset.ID) {
		return true
	}
	// The recommended OpenCode Go bundle was introduced after the individual
	// route presets. Treat a modified legacy route as part of the bundle so the
	// one-step installer can preserve it and add only the missing routes.
	return strings.TrimSpace(preset.ID) == "opencode-go-recommended" &&
		strings.TrimSpace(existing.PresetID) == strings.TrimSpace(entry.Name)
}

func providerEntryCoreMatches(existing, preset config.ProviderEntry) bool {
	sameBase := normalizeProviderURL(existing.BaseURL) == normalizeProviderURL(preset.BaseURL)
	if route, ok := provider.OfficialOpenCodeGoRoute(preset.Kind, preset.BaseURL); ok {
		existingRoute, official := provider.OfficialOpenCodeGoRoute(existing.Kind, existing.BaseURL)
		sameBase = official && existingRoute == route
	}
	return strings.EqualFold(strings.TrimSpace(existing.Kind), strings.TrimSpace(preset.Kind)) &&
		sameBase &&
		strings.TrimSpace(existing.RequestURL) == strings.TrimSpace(preset.RequestURL) &&
		existing.AuthHeader == preset.AuthHeader
}

func normalizeProviderURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err == nil && u.Scheme != "" && u.Host != "" {
		u.Scheme = strings.ToLower(u.Scheme)
		u.Host = strings.ToLower(u.Host)
		u.Path = strings.TrimRight(u.Path, "/")
		u.RawPath = ""
		u.RawQuery = ""
		u.Fragment = ""
		return strings.TrimRight(u.String(), "/")
	}
	return strings.TrimRight(raw, "/")
}

func uniqueNonEmptyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func officialProviderAddedSet(cfg *config.Config) map[string]bool {
	out := map[string]bool{}
	if cfg == nil {
		return out
	}
	access := providerAccessSet(cfg.Desktop.ProviderAccess)
	for i := range cfg.Providers {
		p := cfg.Providers[i]
		if !access[p.Name] {
			continue
		}
		if kind := officialProviderKindFromEntry(p); kind != "" {
			out[kind] = true
		}
	}
	return out
}

// AddProviderPresetAccess installs one editable custom-provider preset. Unlike
// official built-ins, these entries are saved as normal providers so users can
// tweak endpoints, model lists, and capability overrides after the one-click
// setup path.
func (a *App) AddProviderPresetAccess(id, key string) (string, error) {
	return a.applyModelConfigChangeWithWarning("provider access", func(c *config.Config) error { return addProviderPresetConfig(c, id, key) })
}

func addProviderPresetConfig(c *config.Config, id, key string) error {
	preset, ok := config.CuratedProviderPreset(id)
	if !ok {
		return fmt.Errorf("unknown provider preset %q", id)
	}
	if len(preset.Entries) == 0 {
		return fmt.Errorf("provider preset %q has no provider entries", id)
	}
	keyEnv := strings.TrimSpace(preset.KeyEnv)
	if keyEnv == "" {
		for _, e := range preset.Entries {
			if keyEnv = strings.TrimSpace(e.APIKeyEnv); keyEnv != "" {
				break
			}
		}
	}
	missing, _, conflicts := providerPresetInstallPlan(c, preset)
	if len(conflicts) > 0 {
		return providerPresetAlreadyAddedError(preset.ID, conflicts)
	}
	if len(missing) == 0 {
		return nil
	}
	names := make([]string, 0, len(missing))
	for _, e := range missing {
		if strings.TrimSpace(key) != "" {
			e.APIKeyEnv = keyEnv
		}
		if e.DisplayName == "" {
			e.DisplayName = preset.Label
		}
		if err := c.UpsertProvider(e); err != nil {
			return err
		}
		names = append(names, e.Name)
	}
	addProviderAccess(c, names...)
	if preset.ID == "opencode-go-recommended" && providerDefaultNeedsReplacement(c) {
		if err := c.SetDefaultModel("opencode-go/glm-5.3"); err != nil {
			return err
		}
	}
	if strings.TrimSpace(key) != "" {
		env, err := c.StageModelCredentialLocked(key)
		if err != nil {
			return err
		}
		for _, route := range preset.Entries {
			if entry, ok := c.Provider(route.Name); ok {
				entry.APIKeyEnv = env
			}
		}
	}
	return nil
}

func providerDefaultNeedsReplacement(c *config.Config) bool {
	if c == nil || strings.TrimSpace(c.DefaultModel) == "" {
		return true
	}
	entry, ok := c.ResolveModel(c.DefaultModel)
	return !ok || !entry.Configured()
}

// ResetProviderPresetAccess intentionally overwrites same-name provider entries
// with the curated preset template. It only mutates config; provider secrets stay
// in Deepzora home .env under whichever api_key_env the resulting preset uses.
func (a *App) ResetProviderPresetAccess(id string) error {
	return a.applyModelConfigChange(func(c *config.Config) error { return resetProviderPresetConfig(c, id) })
}

func resetProviderPresetConfig(c *config.Config, id string) error {
	preset, ok := config.CuratedProviderPreset(id)
	if !ok {
		return fmt.Errorf("unknown provider preset %q", id)
	}
	if len(preset.Entries) == 0 {
		return fmt.Errorf("provider preset %q has no provider entries", id)
	}
	if existing := existingProviderNames(c, preset.Entries); len(existing) == 0 {
		return providerPresetNoExistingProviderError(preset.ID)
	}
	names := make([]string, 0, len(preset.Entries))
	for _, e := range preset.Entries {
		if existing, ok := c.Provider(e.Name); ok {
			e.APIKeyEnv = existing.APIKeyEnv
		}
		if err := c.UpsertProvider(e); err != nil {
			return err
		}
		names = append(names, e.Name)
	}
	addProviderAccess(c, names...)
	return nil
}

func existingProviderNames(c *config.Config, entries []config.ProviderEntry) []string {
	if c == nil || len(entries) == 0 {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			continue
		}
		if _, ok := c.Provider(name); ok {
			names = append(names, name)
		}
	}
	return names
}

// providerPresetInstallPlan makes preset installation idempotent while still
// refusing to overwrite a same-name provider that belongs to another route.
// Existing entries that match the preset's provider identity are preserved;
// modified entries are reported separately, and only missing entries are
// returned for installation.
func providerPresetInstallPlan(c *config.Config, preset config.ProviderPreset) (missing, modified []config.ProviderEntry, conflicts []string) {
	if c == nil {
		return append([]config.ProviderEntry(nil), preset.Entries...), nil, nil
	}
	for _, entry := range preset.Entries {
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			continue
		}
		existing, ok := c.Provider(name)
		if !ok {
			missing = append(missing, entry)
			continue
		}
		if providerEntryCoreMatches(*existing, entry) {
			continue
		}
		if providerEntryBelongsToPreset(*existing, preset, entry) {
			modified = append(modified, entry)
			continue
		}
		conflicts = append(conflicts, name)
	}
	return missing, modified, conflicts
}

func providerPresetAlreadyAddedError(id string, names []string) error {
	return fmt.Errorf("provider preset %q cannot be added because provider name(s) already exist: %s; edit, rename, or remove the existing provider before adding it again", id, strings.Join(names, ", "))
}

func providerPresetNoExistingProviderError(id string) error {
	return fmt.Errorf("provider preset %q cannot be reset because no same-name provider exists; add the preset instead", id)
}
