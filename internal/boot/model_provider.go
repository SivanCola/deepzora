package boot

import (
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/netclient"
	"github.com/SivanCola/deepzora/internal/provider"
)

// NewProvider builds a provider.Provider from a configured entry. Exported so
// custom assemblers (e.g. the ACP per-session factory) can reuse it without
// going through the full Build.
func NewProvider(e *config.ProviderEntry) (provider.Provider, error) {
	return NewProviderWithProxy(e, netclient.ProxySpec{Mode: netclient.ModeAuto})
}

// NewProviderWithProxy builds a provider.Provider with the configured ordinary
// network proxy settings.
func NewProviderWithProxy(e *config.ProviderEntry, proxy netclient.ProxySpec) (provider.Provider, error) {
	return NewProviderWithProxyAndModelInfo(e, proxy, nil)
}

// NewProviderWithProxyAndModelInfo builds a provider while preserving the
// adapter-resolved metadata for the exact model instance.
func NewProviderWithProxyAndModelInfo(e *config.ProviderEntry, proxy netclient.ProxySpec, modelInfo *provider.ModelInfo) (provider.Provider, error) {
	return newProviderWithSearchMode(e, proxy, modelInfo, true)
}

// clientSearch suppresses new native searches while retaining the adapter's
// ability to read and replay existing native search history.
func newProviderWithSearchMode(e *config.ProviderEntry, proxy netclient.ProxySpec, modelInfo *provider.ModelInfo, clientSearch bool) (provider.Provider, error) {
	return newProviderWithSearchModeAndRegistry(e, proxy, modelInfo, clientSearch, nil)
}

func newProviderWithSearchModeAndRegistry(e *config.ProviderEntry, proxy netclient.ProxySpec, modelInfo *provider.ModelInfo, clientSearch bool, registry *provider.Registry) (provider.Provider, error) {
	return newProviderWithSearchModeRegistryAndCapabilities(e, proxy, modelInfo, clientSearch, registry, nil)
}

func newProviderWithSearchModeRegistryAndCapabilities(e *config.ProviderEntry, proxy netclient.ProxySpec, modelInfo *provider.ModelInfo, clientSearch bool, registry *provider.Registry, capabilities *config.ModelCapabilityResolver) (provider.Provider, error) {
	// Runtime callers may share the resolved config entry across role/provider
	// factories. Repair a private copy so construction cannot race or mutate the
	// caller while still honoring exact catalog routes.
	e = config.ResolveReasoningEntry(e)
	if err := config.ValidateProviderEndpoint(e); err != nil {
		return nil, err
	}
	if modelInfo == nil {
		resolver := capabilities
		if resolver == nil {
			resolver = config.NewModelCapabilityResolver()
		}
		resolved := resolver.Resolve(e)
		modelInfo = &resolved.ModelInfo
	}
	withFacts := e.WithCatalogFacts(*modelInfo)
	e = &withFacts
	reasoning := config.ReasoningCapabilityForEntry(e)
	if err := reasoning.Validate(e.Model, config.EffectiveEffort(e)); err != nil {
		return nil, err
	}
	var newProvider func(string, provider.Config) (provider.Provider, error)
	if registry != nil {
		newProvider = registry.New
	} else {
		newProvider = provider.New
	}
	return newProvider(e.Kind, provider.Config{
		Name: e.Name, DisplayName: e.DisplayName, Protocol: e.Kind,
		BaseURL: e.BaseURL, Model: e.Model, APIKey: e.APIKey(), ModelInfo: modelInfo,
		// Pass the key's env var so auth failures can name where to fix it, plus
		// provider-kind-specific knobs. EffectiveEffort applies a configured
		// default_effort when the user has not explicitly selected /effort.
		Extra: map[string]any{
			"api_key_env":        e.APIKeyEnv,
			"api_key_source":     e.APIKeySourceLabel(),
			"thinking":           e.Thinking,
			"effort":             config.EffectiveEffort(e),
			"supported_efforts":  e.SupportedEfforts,
			"default_effort":     reasoning.Default,
			"reasoning_protocol": config.ReasoningProtocolForEntry(e),
			"max_output_tokens":  e.MaxOutputTokens,
			"request_url":        e.RequestURL,
			"headers":            e.Headers,
			"extra_body":         e.ExtraBody,
			"auth_header":        e.AuthHeader,
			"proxy_spec":         proxy,
			"vision":             config.EffectiveVisionWithResolver(e, capabilities),
			"vision_detail":      e.VisionDetail,
			"web_search":         config.EffectiveWebSearch(e),
			"client_web_search":  clientSearch,
			"reject_redirects":   !clientSearch,
			"mode":               e.ResponsesMode,
			// Keep nil as nil so the responses provider can vendor-detect its
			// default instead of accidentally treating every endpoint as stateful.
		},
	})
}
