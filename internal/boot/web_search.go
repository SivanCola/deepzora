package boot

import (
	"slices"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/i18n"
	"github.com/SivanCola/deepzora/internal/netclient"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/tool"
	"github.com/SivanCola/deepzora/internal/websearch"
)

func addWebSearch(reg *tool.Registry, cfg *config.Config, current *config.ProviderEntry, proxy netclient.ProxySpec, sink event.Sink) {
	addWebSearchWithRegistry(reg, cfg, current, proxy, sink, nil)
}

func addWebSearchWithRegistry(reg *tool.Registry, cfg *config.Config, current *config.ProviderEntry, proxy netclient.ProxySpec, sink event.Sink, registry *provider.Registry) {
	addWebSearchWithRegistryAndCapabilities(reg, cfg, current, proxy, sink, registry, nil)
}

func addWebSearchWithRegistryAndCapabilities(reg *tool.Registry, cfg *config.Config, current *config.ProviderEntry, proxy netclient.ProxySpec, sink event.Sink, registry *provider.Registry, capabilities *config.ModelCapabilityResolver) {
	if cfg.Environment.Offline || (len(cfg.Tools.Enabled) > 0 && !slices.Contains(cfg.Tools.Enabled, "web_search")) {
		return
	}
	selection := cfg.ResolveWebSearch(current)
	if selection.Status == "invalid" && sink != nil {
		sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelInfo, Code: "web_search_model_unavailable", Text: i18n.M.SearchModelUnavailable + " " + selection.Reason})
	}
	entry := selection.Entry
	if entry == nil {
		return
	}
	reg.Add(&websearch.Tool{
		ReportSourcesStatus: func(status string) {
			if sink != nil && status == provider.SourcesNotProvided {
				sink.Emit(event.Event{Kind: event.Notice, Level: event.LevelInfo, Code: "search_sources_not_provided", Text: i18n.M.SearchSourcesNotProvided})
			}
		},
		Factory: func() (provider.Provider, error) {
			return newProviderWithSearchModeRegistryAndCapabilities(entry, proxy, nil, false, registry, capabilities)
		},
		ReportUsage: func(usage *provider.Usage) {
			if sink != nil {
				sink.Emit(event.Event{Kind: event.Usage, ModelRef: modelRefFromEntry(entry), Usage: usage, Pricing: entry.Price, UsageSource: "web-search"})
			}
		},
	})
}
