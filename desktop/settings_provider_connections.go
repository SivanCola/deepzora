package service

import (
	"crypto/rand"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/provider"
)

func officialProviderTemplate(kind string) ([]config.ProviderEntry, string, error) {
	webSearchEnabled := true
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "deepseek", "deepseek-official":
		// Freeze the official USD regional table; display currency is independent.
		return []config.ProviderEntry{{
			Name:            "deepseek",
			Kind:            "openai",
			BaseURL:         "https://api.deepseek.com",
			Models:          []string{"deepseek-flash", "deepseek-v4-pro"},
			Default:         "deepseek-flash",
			APIKeyEnv:       "DEEPSEEK_API_KEY",
			BalanceURL:      "https://api.deepseek.com/user/balance",
			Thinking:        "enabled",
			WebSearch:       &webSearchEnabled,
			ContextWindow:   1_000_000,
			BillingCurrency: "USD",
			BillingMode:     "payg",
			Prices:          config.DeepSeekV4PricesForCurrency("USD"),
			ModelOverrides: map[string]config.ProviderModelOverride{
				"deepseek-flash":  {SupportedEfforts: []string{"disabled", "low", "high", "max"}, DefaultEffort: "high"},
				"deepseek-v4-pro": {SupportedEfforts: []string{"disabled", "low", "high", "max"}, DefaultEffort: "high"},
			},
		}}, "DEEPSEEK_API_KEY", nil
	default:
		return nil, "", fmt.Errorf("unknown official provider template %q", kind)
	}
}

func chatProviderModels(models []string) []string {
	out := make([]string, 0, len(models))
	seen := map[string]bool{}
	for _, model := range models {
		model = strings.TrimSpace(model)
		if model == "" || seen[model] || !config.IsLikelyChatModel(model) {
			continue
		}
		seen[model] = true
		out = append(out, model)
	}
	return out
}

func providerDefaultForModels(currentDefault string, models []string) string {
	currentDefault = strings.TrimSpace(currentDefault)
	if currentDefault != "" {
		if slices.Contains(models, currentDefault) {
			return currentDefault
		}
	}
	if len(models) > 0 {
		return models[0]
	}
	return ""
}

func saveProviderConfig(c *config.Config, p ProviderView) error {
	if c == nil {
		return fmt.Errorf("config is nil")
	}
	e := config.ProviderEntry{Name: p.Name}
	existing := false
	for i := range c.Providers {
		if c.Providers[i].Name == p.Name {
			e = c.Providers[i]
			existing = true
			break
		}
	}
	original := e
	e.Name = p.Name
	if p.DisplayName != nil {
		e.DisplayName = strings.TrimSpace(*p.DisplayName)
	}
	e.Kind = p.Kind
	e.BaseURL = p.BaseURL
	e.RequestURL = strings.TrimSpace(p.RequestURL)

	e.ModelsURL = strings.TrimSpace(p.ModelsURL)
	e.APIKeyEnv = p.APIKeyEnv
	e.Headers = p.Headers
	e.ExtraBody = p.ExtraBody
	e.AuthHeader = p.AuthHeader
	config.RepairProviderEndpointContract(&e)
	e.NoProxy = p.NoProxy
	e.BalanceURL = strings.TrimSpace(p.BalanceURL)
	e.ContextWindow = p.ContextWindow
	e.ReasoningProtocol = p.ReasoningProtocol
	e.Thinking = providerThinkingForSettings(p.Thinking)
	// Preserve advanced search overrides only for verified endpoints, never for a new URL.
	if config.IsOfficialDeepSeekSearchEndpoint(&e) {
		enabled := p.WebSearch
		e.WebSearch = &enabled
	} else if !config.SupportsServerWebSearch(&e) || !existing || config.IsOfficialDeepSeekSearchEndpoint(&original) {
		e.WebSearch = nil
	}
	e.SupportedEfforts = p.SupportedEfforts
	e.DefaultEffort = p.DefaultEffort
	e.Model = ""
	e.Models = nil
	e.Default = ""
	e.VisionModels = nil
	models := chatProviderModels(p.Models)
	if len(models) > 0 {
		e.Model = models[0] // also satisfies validateProvider's model requirement
		e.Models = models
		e.ModelOverrides = providerModelOverridesForSave(p.ModelOverrides, models)

		if len(models) > 1 {
			e.Default = providerDefaultForModels(p.Default, models)
		}
	} else {
		e.Vision = false
		e.VisionModels = nil
		e.ModelOverrides = nil
	}
	if err := config.ValidateProviderEndpoint(&e); err != nil {
		return err
	}
	if err := c.UpsertProvider(e); err != nil {
		return err
	}
	addProviderAccess(c, p.Name)
	return nil
}

// RenameProviderConnections updates display metadata only; route identities and
// other settings are read from the latest configuration under the edit lock.
func (a *App) RenameProviderConnections(names []string, displayName string) error {
	return a.applyModelConfigChange(func(c *config.Config) error { return renameProviderConnections(c, names, displayName) })
}

func renameProviderConnections(c *config.Config, names []string, displayName string) error {
	for _, name := range names {
		if _, ok := c.Provider(name); !ok {
			return fmt.Errorf("provider %q not found", name)
		}
	}
	for _, name := range names {
		p, _ := c.Provider(name)
		p.DisplayName = strings.TrimSpace(displayName)
	}
	return nil
}

// SaveProvider adds or updates a provider. Enabled models are persisted through
// `models` even when only one model is selected, while `model` remains populated
// in-memory for validation/back-compat. The shared key/endpoint live on the entry.
func (a *App) SaveProvider(p ProviderView) error {
	return a.applyModelConfigChange(func(c *config.Config) error {
		return saveProviderConfig(c, p)
	})
}

// SetProviderWebSearch updates every provider represented by one Settings
// access card in a single config transaction. Current DeepSeek references can
// remain separate when their custom transport fields differ, so changing only
// the first profile would leave the grouped control in a contradictory state.
func (a *App) SetProviderWebSearch(names []string, enabled bool) error {
	return a.applyModelConfigChange(func(c *config.Config) error {
		return setProviderWebSearchConfig(c, names, enabled)
	})
}

func setProviderWebSearchConfig(c *config.Config, names []string, enabled bool) error {
	seen := make(map[string]bool, len(names))
	providers := make([]*config.ProviderEntry, 0, len(names))
	for _, rawName := range names {
		name := strings.TrimSpace(rawName)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		entry, ok := c.Provider(name)
		if !ok {
			return fmt.Errorf("provider %q not found", name)
		}
		if !config.IsOfficialDeepSeekSearchEndpoint(entry) {
			return fmt.Errorf("provider %q does not support configurable server-side web search", name)
		}
		providers = append(providers, entry)
	}
	if len(providers) == 0 {
		return fmt.Errorf("provider list is empty")
	}
	for _, entry := range providers {
		value := enabled
		entry.WebSearch = &value
	}
	return nil
}

// AddProviderConnection copies a preset or existing connection without sharing its credential.
func (a *App) AddProviderConnection(presetID, sourceName, key string) (string, error) {
	return a.addProviderConnection(presetID, sourceName, key, "", "")
}

// AddProviderConnectionWithURL overrides only the new connection, never the preset.
func (a *App) AddProviderConnectionWithURL(presetID, sourceName, key, baseURL string) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", fmt.Errorf("invalid provider base URL")
	}
	return a.addProviderConnection(presetID, sourceName, key, baseURL, "")
}

// AddProviderConnectionWithOptions applies overrides to the new connection only.
func (a *App) AddProviderConnectionWithOptions(presetID, sourceName, key, baseURL, kind string) (string, error) {
	return a.addProviderConnection(presetID, sourceName, key, strings.TrimSpace(baseURL), kind)
}

// Validate the same endpoint before discovery and commit. A failed save must
// never be the first time we reject the destination of a credentialed probe.
func validateProviderConnectionOptions(kind, baseURL string) error {
	switch kind {
	case "", "openai", "responses", "anthropic":
	default:
		return fmt.Errorf("invalid provider protocol")
	}
	if baseURL == "" {
		return nil
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("invalid provider base URL")
	}
	return nil
}

func (a *App) addProviderConnection(presetID, sourceName, key, baseURL, kind string) (string, error) {
	catalog, err := a.discoverMagpieConnection(presetID, sourceName, key, baseURL, kind)
	if err != nil {
		return "", err
	}
	var added []config.ProviderEntry
	warning, err := a.applyModelConfigChangeWithWarning("provider access", func(c *config.Config) error {
		before := len(c.Providers)
		change := ModelSettingsChange{PresetID: presetID, Name: sourceName, Key: &key, BaseURL: baseURL, Protocol: kind}
		if err := addProviderConnectionConfig(c, change, catalog); err != nil {
			return err
		}
		added = append(added, c.Providers[before:]...)
		return nil
	})
	if err == nil {
		cacheConnectionCatalog(added, catalog)
	}
	return warning, err
}

func addProviderConnectionConfig(c *config.Config, change ModelSettingsChange, catalogs ...[]provider.ModelInfo) error {
	presetID, sourceName, baseURL, kind := change.PresetID, change.Name, change.BaseURL, change.Protocol
	if err := validateProviderConnectionOptions(kind, baseURL); err != nil {
		return err
	}
	var connectionID [16]byte
	if _, err := rand.Read(connectionID[:]); err != nil {
		return err
	}
	entries, catalog, err := providerConnectionTemplate(c, presetID, sourceName)
	if err != nil {
		return err
	}
	endpoints := config.ProtocolEndpointsForCatalog(catalog)
	var prepared []config.ProviderEntry
	initial := change.InitialModel
	for _, entry := range entries {
		applyConnectionOverrides(&entry, kind, baseURL, endpoints)
		if len(catalogs) > 0 && len(catalogs[0]) > 0 {
			entry.Models = make([]string, 0, len(catalogs[0]))
			for _, model := range catalogs[0] {
				entry.Models = append(entry.Models, model.ID)
			}
			if !slices.Contains(entry.Models, entry.Default) {
				entry.Default = entry.Models[0]
			}
		}
		if initial != "" && slices.Contains(entry.ChatModelList(), initial) {
			entry.Default = initial
			initial = ""
		}
		originalName := entry.Name
		entry.Name = fmt.Sprintf("%s-%x", originalName, connectionID)
		if entry.DisplayName == "" {
			entry.DisplayName = originalName
		}
		count := 1
		for _, existing := range c.Providers {
			if existing.DisplayName == entry.DisplayName || strings.HasPrefix(existing.DisplayName, entry.DisplayName+" · ") {
				count++
			}
			if existing.Name == entry.Name {
				return fmt.Errorf("connection identifier collision")
			}
		}
		if sourceName != "" || count > 1 {
			entry.DisplayName = fmt.Sprintf("%s · %d", entry.DisplayName, count)
		}
		if sourceName != "" {
			entry.Headers = nil
		} // Custom headers may contain credentials.
		entry.APIKeyEnv = fmt.Sprintf("DEEPZORA_CONNECTION_%X_%X_KEY", connectionID, []byte(originalName))
		if err := c.UpsertProvider(entry); err != nil {
			return err
		}
		addProviderAccess(c, entry.Name)
		prepared = append(prepared, entry)
	}
	if initial != "" {
		return fmt.Errorf("selected model is not available on this connection")
	}
	// Validate every entry before the first credential write.
	for _, entry := range prepared {
		env, err := c.StageModelCredentialLocked(modelSettingsKey(change))
		if err != nil {
			return err
		}
		p, _ := c.Provider(entry.Name)
		p.APIKeyEnv = env
	}
	return nil
}

func applyConnectionOverrides(entry *config.ProviderEntry, kind, baseURL string, endpoints map[string]config.ProviderProtocolEndpoint) {
	if kind != "" && kind != entry.Kind {
		entry.Kind = kind
		entry.RequestURL = ""
		entry.ModelsURL = ""
		entry.ExtraBody = nil
		entry.AuthHeader = false
		entry.Thinking = ""
		entry.Effort = ""
		entry.ResponsesMode = ""
	}
	if baseURL != "" {
		entry.BaseURL = baseURL
		entry.RequestURL = ""
		entry.ModelsURL = ""
	}
	if endpoint, ok := endpoints[entry.Kind]; ok && strings.TrimRight(entry.BaseURL, "/") == strings.TrimRight(endpoint.BaseURL, "/") {
		// Only set affirmative catalog options; don't erase preset defaults.
		if endpoint.AuthHeader {
			entry.AuthHeader = true
		}
		if endpoint.ResponsesMode != "" {
			entry.ResponsesMode = endpoint.ResponsesMode
		}
	}
}

func providerConnectionTemplate(c *config.Config, presetID, sourceName string) ([]config.ProviderEntry, config.ProviderCatalog, error) {
	var entries []config.ProviderEntry
	var catalog config.ProviderCatalog
	if presetID != "" {
		preset, ok := config.CuratedProviderPreset(presetID)
		if !ok {
			return nil, catalog, fmt.Errorf("unknown preset %q", presetID)
		}
		catalog = config.CatalogForProviderPreset(preset)
		entries = append(entries, preset.Entries...)
		for i := range entries {
			if entries[i].DisplayName == "" {
				entries[i].DisplayName = preset.Label
			}
		}
	} else {
		for _, p := range c.Providers {
			if p.Name == sourceName {
				entries = append(entries, p)
				break
			}
		}
	}
	if len(entries) == 0 && presetID == "" {
		for _, p := range config.Default().Providers {
			if p.Name == sourceName {
				entries = append(entries, p)
				break
			}
		}
	}
	if len(entries) == 0 {
		return nil, catalog, fmt.Errorf("connection template not found")
	}
	if presetID == "" {
		// The built-in official connection is the DeepSeek catalog.
		if sourceName == "deepseek-flash" || sourceName == "deepseek-pro" {
			catalog = config.ProviderCatalog{BrandID: "deepseek", Region: "global", Product: "api"}
		}
	}
	return entries, catalog, nil
}

func providerVisionModelsFromCapabilities(caps []ProviderModelCapabilityView) []string {
	out := []string{}
	for _, capability := range caps {
		if capability.State == "supported" {
			out = append(out, capability.Model)
		}
	}
	return out
}
