package service

import (
	"net/url"
	"sort"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
)

// ProviderView exposes credential availability and origin. Actual keys stay
// with the credential store and never populate the settings read model.
type ProviderView struct {
	DisplayName               *string                       `json:"displayName,omitempty"`
	Name                      string                        `json:"name"`
	PresetID                  string                        `json:"presetId,omitempty"`
	Catalog                   *config.ProviderCatalog       `json:"catalog,omitempty"`
	BuiltIn                   bool                          `json:"builtIn"`
	Added                     bool                          `json:"added"`
	Kind                      string                        `json:"kind"`
	BaseURL                   string                        `json:"baseUrl"`
	RequestURL                string                        `json:"requestUrl"`
	Models                    []string                      `json:"models"`
	VisionModels              []string                      `json:"visionModels"` // derived image-capable models
	VisionCapability          string                        `json:"visionCapability,omitempty"`
	ModelsURL                 string                        `json:"modelsUrl"`
	Default                   string                        `json:"default"`
	APIKeyEnv                 string                        `json:"apiKeyEnv"`
	Headers                   map[string]string             `json:"headers"`
	ExtraBody                 map[string]any                `json:"extraBody"`
	AuthHeader                bool                          `json:"authHeader"`
	NoProxy                   bool                          `json:"noProxy"`
	KeySet                    bool                          `json:"keySet"` // the env var currently resolves to a non-empty value
	RequiresKey               bool                          `json:"requiresKey"`
	Configured                bool                          `json:"configured"` // selectable: either key is present or no key is required
	KeySource                 string                        `json:"keySource,omitempty"`
	KeySourcePath             string                        `json:"keySourcePath,omitempty"`
	BalanceURL                string                        `json:"balanceUrl"`
	ContextWindow             int                           `json:"contextWindow"`
	ReasoningProtocol         string                        `json:"reasoningProtocol"`
	Thinking                  string                        `json:"thinking"`
	WebSearch                 bool                          `json:"webSearch"`
	ServerWebSearchCapability bool                          `json:"serverWebSearchCapability"`
	SupportedEfforts          []string                      `json:"supportedEfforts"`
	DefaultEffort             string                        `json:"defaultEffort"`
	ModelOverrides            []ProviderModelOverrideView   `json:"modelOverrides"`
	ModelCapabilities         []ProviderModelCapabilityView `json:"modelCapabilities"`
	// ModelCatalogFingerprint is an opaque digest of the provider identity and
	// current model selection. Background discovery must compare it while holding
	// the config edit lock before applying a narrow catalog-only update.
	ModelCatalogFingerprint string `json:"modelCatalogFingerprint"`
}

type ProviderModelCapabilityView struct {
	DisplayName             string                        `json:"displayName,omitempty"`
	Reasoning               *config.ResolvedReasoningView `json:"reasoning,omitempty"`
	Model                   string                        `json:"model"`
	InputModalities         []string                      `json:"inputModalities"`
	State                   string                        `json:"state"`
	Source                  string                        `json:"source"`
	AutomaticState          string                        `json:"automaticState"`
	AutomaticSource         string                        `json:"automaticSource"`
	ImageInputEnableAllowed bool                          `json:"imageInputEnableAllowed"`
	ImageInputBlockReason   string                        `json:"imageInputBlockReason,omitempty"`
}

type ProviderModelCatalogUpdate struct {
	Name                string                          `json:"name"`
	ExpectedFingerprint string                          `json:"expectedFingerprint"`
	Models              []string                        `json:"models"`
	Default             string                          `json:"default"`
	ModelCapabilities   []ProviderModelCapabilityUpdate `json:"modelCapabilities,omitempty"`
}

type ProviderModelCapabilityUpdate struct {
	Model           string   `json:"model"`
	InputModalities []string `json:"inputModalities"`
}
type ProviderPresetView struct {
	Catalog              config.ProviderCatalog `json:"catalog"`
	ID                   string                 `json:"id"`
	Label                string                 `json:"label"`
	Description          string                 `json:"description"`
	KeyEnv               string                 `json:"keyEnv"`
	Recommended          bool                   `json:"recommended,omitempty"`
	BillingMode          string                 `json:"billingMode,omitempty"`
	DisplayGroup         string                 `json:"displayGroup,omitempty"`
	DisplaySection       string                 `json:"displaySection,omitempty"`
	DisplayTier          string                 `json:"displayTier,omitempty"`
	RouteKind            string                 `json:"routeKind,omitempty"`
	Optional             bool                   `json:"optional,omitempty"`
	DisplayOrder         int                    `json:"displayOrder,omitempty"`
	ProviderNames        []string               `json:"providerNames"`
	Models               []string               `json:"models"`
	Added                bool                   `json:"added"`
	Status               string                 `json:"status"`
	StatusProviderNames  []string               `json:"statusProviderNames"`
	MissingProviderNames []string               `json:"missingProviderNames,omitempty"`
	KeySet               bool                   `json:"keySet"`
	RequiresKey          bool                   `json:"requiresKey"`
	Configured           bool                   `json:"configured"`
	KeySource            string                 `json:"keySource,omitempty"`
	KeySourcePath        string                 `json:"keySourcePath,omitempty"`
}

const (
	providerPresetStatusAvailable         = "available"
	providerPresetStatusInstalled         = "installed"
	providerPresetStatusPartial           = "partial"
	providerPresetStatusInstalledModified = "installed_modified"
	providerPresetStatusNameConflict      = "name_conflict"
	providerPresetStatusSimilarExisting   = "similar_existing"
)

type ProviderModelOverrideView struct {
	Model             string   `json:"model"`
	DisplayName       string   `json:"displayName,omitempty"`
	ReasoningProtocol string   `json:"reasoningProtocol"`
	Thinking          string   `json:"thinking"`
	SupportedEfforts  []string `json:"supportedEfforts"`
	DefaultEffort     string   `json:"defaultEffort"`
	Vision            *bool    `json:"vision"`
	WebSearch         *bool    `json:"webSearch"`
	ContextWindow     int      `json:"contextWindow,omitempty"`
	MaxOutputTokens   int      `json:"maxOutputTokens,omitempty"`
}

func providerModelOverridesForView(overrides map[string]config.ProviderModelOverride, models []string) []ProviderModelOverrideView {
	if len(overrides) == 0 {
		return []ProviderModelOverrideView{}
	}
	modelSet := map[string]bool{}
	for _, model := range models {
		modelSet[model] = true
	}
	keys := make([]string, 0, len(overrides))
	for model := range overrides {
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}
		if len(modelSet) > 0 && !modelSet[model] {
			continue
		}
		keys = append(keys, model)
	}
	sort.Strings(keys)
	out := make([]ProviderModelOverrideView, 0, len(keys))
	for _, model := range keys {
		ov := overrides[model]
		out = append(out, ProviderModelOverrideView{
			Model:             model,
			DisplayName:       ov.DisplayName,
			ReasoningProtocol: ov.ReasoningProtocol,
			SupportedEfforts:  nonNil(ov.SupportedEfforts),
			DefaultEffort:     ov.DefaultEffort,
			Vision:            ov.Vision,
			WebSearch:         ov.WebSearch,
			ContextWindow:     ov.ContextWindow,
			MaxOutputTokens:   ov.MaxOutputTokens,
		})
	}
	return out
}

func providerModelOverridesForSave(overrides []ProviderModelOverrideView, models []string) map[string]config.ProviderModelOverride {
	if len(overrides) == 0 {
		return nil
	}
	modelSet := map[string]bool{}
	for _, model := range models {
		modelSet[model] = true
	}
	out := map[string]config.ProviderModelOverride{}
	for _, item := range overrides {
		model := strings.TrimSpace(item.Model)
		if model == "" || (len(modelSet) > 0 && !modelSet[model]) {
			continue
		}
		ov := config.ProviderModelOverride{
			DisplayName:       strings.TrimSpace(item.DisplayName),
			ReasoningProtocol: strings.TrimSpace(item.ReasoningProtocol),
			SupportedEfforts:  nonNil(item.SupportedEfforts),
			DefaultEffort:     strings.TrimSpace(item.DefaultEffort),
			Vision:            item.Vision,
			WebSearch:         item.WebSearch,
			ContextWindow:     max(item.ContextWindow, 0),
			MaxOutputTokens:   item.MaxOutputTokens,
		}
		if ov.DisplayName == "" && strings.TrimSpace(ov.ReasoningProtocol) == "" && len(ov.SupportedEfforts) == 0 && strings.TrimSpace(ov.DefaultEffort) == "" && ov.Vision == nil && ov.WebSearch == nil && ov.ContextWindow == 0 && ov.MaxOutputTokens == 0 {
			continue
		}
		out[model] = ov
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func officialProviderHost(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func officialProviderKindFromEntry(p config.ProviderEntry) string {
	if officialProviderHost(p.BaseURL) != "api.deepseek.com" {
		return ""
	}
	switch strings.TrimSpace(p.Name) {
	case "deepseek", "deepseek-flash", "deepseek-pro":
		return "deepseek"
	}
	return ""
}

func isOfficialBuiltInProvider(p config.ProviderEntry) bool {
	return officialProviderKindFromEntry(p) != ""
}

func providerAccessSet(names []string) map[string]bool {
	out := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" {
			out[name] = true
		}
	}
	return out
}

func addProviderAccess(c *config.Config, names ...string) {
	seen := providerAccessSet(c.Desktop.ProviderAccess)
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		c.Desktop.ProviderAccess = append(c.Desktop.ProviderAccess, name)
		seen[name] = true
	}
}

func removeProviderAccess(c *config.Config, names ...string) {
	remove := providerAccessSet(names)
	if len(remove) == 0 {
		return
	}
	out := c.Desktop.ProviderAccess[:0]
	for _, name := range c.Desktop.ProviderAccess {
		if !remove[name] {
			out = append(out, name)
		}
	}
	c.Desktop.ProviderAccess = out
}

func providerViewFromEntry(p config.ProviderEntry, builtIn, added bool) ProviderView {
	return providerViewFromEntryForRoot(p, builtIn, added, ".")
}

func providerViewFromEntryForRoot(p config.ProviderEntry, builtIn, added bool, root string) ProviderView {
	return providerViewFromEntryForRootWithResolver(p, builtIn, added, root, nil)
}

func providerViewFromEntryForRootWithResolver(p config.ProviderEntry, builtIn, added bool, root string, resolver *config.CredentialResolver) ProviderView {
	return providerViewFromEntryForRootWithResolverAndCredentials(p, builtIn, added, root, resolver, providerCredentialsRevision())
}

func providerViewFromEntryForRootWithResolverAndCredentials(p config.ProviderEntry, builtIn, added bool, root string, resolver *config.CredentialResolver, credentialsRevision string) ProviderView {
	models := p.ChatModelList()
	if resolver == nil {
		resolver = config.NewCredentialResolverForRoot(root)
	}
	key := resolver.ResolveGlobalFirst(p.APIKeyEnv)
	requiresKey := p.RequiresAPIKey()
	visionCapability := "configurable"
	if !config.CanConfigureVision(&p) {
		visionCapability = "unsupported"
	}
	modelCapabilities := providerModelCapabilitiesForView(p, models)
	presetID, catalog, hasCatalog := config.CatalogForProviderEntry(&p)
	var catalogView *config.ProviderCatalog
	if hasCatalog {
		catalogView = &catalog
	}
	return ProviderView{
		DisplayName: &p.DisplayName, Name: p.Name, PresetID: presetID, Catalog: catalogView, BuiltIn: builtIn, Added: added, Kind: p.Kind, BaseURL: p.BaseURL, RequestURL: p.RequestURL,
		Models: nonNil(models), VisionModels: nonNil(providerVisionModelsFromCapabilities(modelCapabilities)), VisionCapability: visionCapability, ModelsURL: p.ModelsURL, Default: p.DefaultModel(),
		APIKeyEnv:                 p.APIKeyEnv,
		Headers:                   nonNilStringMap(p.Headers),
		ExtraBody:                 nonNilAnyMap(p.ExtraBody),
		AuthHeader:                p.AuthHeader,
		NoProxy:                   p.NoProxy,
		KeySet:                    key.Set,
		RequiresKey:               requiresKey,
		Configured:                !requiresKey || key.Set,
		KeySource:                 key.Source.Label,
		KeySourcePath:             key.Source.Path,
		BalanceURL:                p.BalanceURL,
		ContextWindow:             p.ContextWindow,
		ReasoningProtocol:         p.ReasoningProtocol,
		Thinking:                  providerThinkingForSettings(p.Thinking),
		WebSearch:                 config.EffectiveIndependentWebSearch(&p),
		ServerWebSearchCapability: (config.IsOfficialDeepSeekSearchEndpoint(&p) || config.HasServerWebSearchCapability(&p)),
		SupportedEfforts:          nonNil(p.SupportedEfforts),
		DefaultEffort:             p.DefaultEffort,
		ModelOverrides:            providerModelOverridesForView(p.ModelOverrides, models),
		ModelCapabilities:         modelCapabilities,
		ModelCatalogFingerprint:   providerModelCatalogFingerprintForCredentials(p, credentialsRevision),
	}
}

func providerThinkingForSettings(thinking string) string {
	normalized := strings.ToLower(strings.TrimSpace(thinking))
	switch normalized {
	case "enabled", "disabled", "adaptive":
		return normalized
	default:
		return ""
	}
}

func officialProviderViews(added map[string]bool) []ProviderView {
	return officialProviderViewsForRoot(added, ".")
}

func officialProviderViewsForRoot(added map[string]bool, root string) []ProviderView {
	return officialProviderViewsForRootWithResolver(added, root, nil)
}

func officialProviderViewsForRootWithResolver(added map[string]bool, root string, resolver *config.CredentialResolver) []ProviderView {
	var out []ProviderView
	if resolver == nil {
		resolver = config.NewCredentialResolverForRoot(root)
	}
	credentialsRevision := providerCredentialsRevision()
	for _, kind := range []string{"deepseek"} {
		entries, _, err := officialProviderTemplate(kind)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			out = append(out, providerViewFromEntryForRootWithResolverAndCredentials(entry, true, added[entry.Name], root, resolver, credentialsRevision))
		}
	}
	return out
}
