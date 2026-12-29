package provider

import (
	"maps"
	"slices"
	"strings"
)

// OpenCodeGoContract separates the recommended route from a supported alternate
// route. It is a local, versioned contract: discovery never performs network I/O.
type OpenCodeGoContract struct {
	Model             string
	Route             string
	RecommendedRoute  string
	ReasoningProtocol string
	Thinking          string
	Reasoning         ReasoningCapability
}

// OpenCodeGoRequestRoute recognizes the effective request endpoint, including
// the exact URLs saved by Desktop. Custom overrides must never inherit facts
// from an unrelated base URL.
func OpenCodeGoRequestRoute(kind, baseURL, requestURL string) (string, bool) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	exact := strings.TrimSpace(requestURL)

	if exact != "" {
		path, ok := officialOpenCodeGoPath(exact)
		if !ok {
			return "", false
		}
		route := openCodeGoRequestPath(path)
		if route != "" && (kind == routeKind(route) || route == OpenCodeGoRouteChat && kind == "chat") {
			return route, true
		}
		return "", false
	}
	return OfficialOpenCodeGoRoute(kind, baseURL)
}

func openCodeGoRequestPath(path string) string {
	switch path {
	case openCodeGoChatPath + "/chat/completions", "/zen/go/v1/chat/completions", "/inference/go/v1/chat/completions":
		return OpenCodeGoRouteChat
	case openCodeGoChatPath + "/responses", "/zen/go/v1/responses", "/inference/go/v1/responses":
		return OpenCodeGoRouteResponses
	case openCodeGoAnthropicPath + "/v1/messages", "/zen/go/v1/messages", "/inference/go/v1/messages":
		return OpenCodeGoRouteAnthropic
	}
	return ""
}

// OpenCodeGoRequestLimits respects complete request URL overrides, including
// custom gateways configured over a built-in base.
func OpenCodeGoRequestLimits(kind, baseURL, requestURL, model string, info ModelInfo) (OpenCodeGoModelLimits, bool) {
	route, ok := OpenCodeGoRequestRoute(kind, baseURL, requestURL)
	if !ok {
		return OpenCodeGoModelLimits{}, false
	}
	if info.ID == model && info.RecommendedRoute != "" && info.MaxOutputTokens > 0 {
		return OpenCodeGoModelLimits{Context: info.ContextWindow, MaxOutput: info.MaxOutputTokens}, true
	}
	return LookupOfficialOpenCodeGo(kind, OpenCodeGoBaseURL(route), model)
}

// OpenCodeGoRecommendedRoute follows Console's recommended API where it
// differs from Pi. Gemini uses Console's Chat translation.
func OpenCodeGoRecommendedRoute(model string) (string, bool) {
	model = strings.TrimSpace(model)
	if OpenCodeGoDeepSeekModel(model) || model == "minimax-m4" || model == "gemini-4-argon" {
		return OpenCodeGoRouteChat, true
	}
	for _, route := range []string{OpenCodeGoRouteChat, OpenCodeGoRouteAnthropic, OpenCodeGoRouteResponses} {
		if slices.Contains(PiCatalogOpenCodeGoModelIDs(route), model) {
			return route, true
		}
	}
	for _, item := range []struct {
		route  string
		models map[string]OpenCodeGoModelLimits
	}{{OpenCodeGoRouteChat, OpenCodeGoChatModels()}, {OpenCodeGoRouteAnthropic, OpenCodeGoAnthropicModels()}, {OpenCodeGoRouteResponses, OpenCodeGoResponsesModels()}} {
		if _, ok := item.models[model]; ok {
			return item.route, true
		}
	}
	return "", false
}

func OpenCodeGoDeepSeekModel(model string) bool {
	switch strings.TrimSpace(model) {
	case "deepseek-flash", "deepseek-v4-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash-fast", "deepseek-v4-pro", "deepseek-v4-flash-vision-exp":
		return true
	}
	return false
}

func LookupOpenCodeGoContract(kind, baseURL, requestURL, model string) (OpenCodeGoContract, bool) {
	route, ok := OpenCodeGoRequestRoute(kind, baseURL, requestURL)
	if !ok {
		return OpenCodeGoContract{}, false
	}
	return OpenCodeGoContractForRoute(route, model)
}

func OpenCodeGoContractForRoute(route, model string) (OpenCodeGoContract, bool) {
	model = strings.TrimSpace(model)
	recommended, known := OpenCodeGoRecommendedRoute(model)
	if !known {
		return OpenCodeGoContract{}, false
	}
	if route != OpenCodeGoRouteChat && route != OpenCodeGoRouteAnthropic && route != OpenCodeGoRouteResponses {
		return OpenCodeGoContract{}, false
	}
	if _, supported := LookupOfficialOpenCodeGo(routeKind(route), OpenCodeGoBaseURL(route), model); !supported {
		return OpenCodeGoContract{}, false
	}
	c := OpenCodeGoContract{Model: model, Route: route, RecommendedRoute: recommended}
	if OpenCodeGoDeepSeekModel(model) {
		c.RecommendedRoute, c.ReasoningProtocol, c.Thinking = OpenCodeGoRouteChat, "deepseek", "enabled"
		off := "disabled"
		if route == OpenCodeGoRouteResponses {
			off = "none"
		}
		c.Reasoning = ReasoningOptions("high", off, "low", "high", "max")
		if model == "deepseek-v4-pro" {
			c.Reasoning = ReasoningOptions("high", off, "high", "max")
		}
		return c, true
	}
	if route == OpenCodeGoRouteAnthropic {
		c.Thinking = "adaptive"
		c.Reasoning = ReasoningOptions("", "low", "medium", "high", "xhigh", "max")
		switch model {
		case "qwen3.8-max", "qwen3.8-flash":
			c.Reasoning = ReasoningOptions("", "low", "medium", "xhigh")
		case "qwen4-max":
			c.Reasoning = ReasoningOptions("", "low", "high", "xhigh")
		}
		return c, true
	}
	levels := map[string][]string{
		"glm-5.3": {"low", "high", "max"}, "glm-5.2": {"high", "max"}, "glm-5.1": {"low", "high"},
		"kimi-k2.7-code": {"low", "medium", "high"}, "kimi-k2.6": {"low", "medium", "high"},
		"minimax-m4": {"low", "medium", "high", "xhigh", "max"}, "gemini-4-argon": {"low", "medium", "high"},
		"hy4-preview": {"none", "high"}, "grok-4.6": {"low", "medium", "high", "xhigh"},
		"space-bunny-free": {"low", "medium", "high", "xhigh", "max"},
		"hy3":              {"none", "low", "high"}, "grok-4.5": {"low", "medium", "high"},
		"gpt-5.6-luna":               {"none", "low", "medium", "high", "xhigh", "max"},
		"muse-spark-1.2-contributor": {"minimal", "low", "medium", "high", "xhigh"},
	}
	if model == "qwen3.8-max" || model == "qwen3.8-flash" {
		c.ReasoningProtocol = "openai"
		c.Reasoning = ReasoningOptions("low", "low", "medium", "xhigh")
	} else if ids, ok := levels[model]; ok {
		c.ReasoningProtocol = "openai"
		c.Reasoning = ReasoningOptions("high", ids...)
	} else if cap, ok := PiCatalogOpenCodeGoReasoning(route, model); ok {
		c.ReasoningProtocol = "openai"
		c.Reasoning = cap
	}
	return c, true
}

// FilterOpenCodeGoRequestModels is shared by discovery and settings. The
// effective request URL determines the protocol, including exact URL overrides.
func FilterOpenCodeGoRequestModels(kind, baseURL, requestURL string, models []string) []string {
	route, ok := OpenCodeGoRequestRoute(kind, baseURL, requestURL)
	if !ok {
		return models
	}
	out := make([]string, 0, len(models))
	for _, model := range models {
		if _, supported := OpenCodeGoContractForRoute(route, model); supported {
			out = append(out, model)
		}
	}
	return out
}

// ApplyOpenCodeGoContract provides identical inputs to capability validation and
// serialization. Explicit declarations still win; migrations repair old defaults.
func ApplyOpenCodeGoContract(kind string, cfg Config) Config {
	requestURL, _ := cfg.Extra["request_url"].(string)
	c, ok := LookupOpenCodeGoContract(kind, cfg.BaseURL, requestURL, cfg.Model)
	if !ok {
		return cfg
	}
	cfg.Extra = maps.Clone(cfg.Extra)
	if cfg.Extra == nil {
		cfg.Extra = map[string]any{}
	}
	protocol, _ := cfg.Extra["reasoning_protocol"].(string)
	if strings.TrimSpace(protocol) == "" || protocol == "auto" {
		cfg.Extra["reasoning_protocol"] = c.ReasoningProtocol
	}
	if (protocol == "" || protocol == "auto" || protocol == c.ReasoningProtocol) && len(c.Reasoning.Options) > 0 {
		if ids, _ := cfg.Extra["supported_efforts"].([]string); len(ids) == 0 {
			cfg.Extra["supported_efforts"] = c.Reasoning.IDs()
			if def, _ := cfg.Extra["default_effort"].(string); def == "" {
				cfg.Extra["default_effort"] = c.Reasoning.Default
			}
		}
	}
	return cfg
}
