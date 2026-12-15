package provider

import (
	"slices"
	"testing"
)

func TestOpenCodeGoDiscoveryFollowsTypedCatalog(t *testing.T) {
	raw := []byte(`{"id":"future-vision","name":"Future","type":"chat","recommended_api":"messages",
		"api":{"messages":{"base_url":"https://example.org"},"chat-completions":{}},
		"modalities":{"input":["text","image/jpeg","image/png","video/mp4"]},
		"capabilities":{"reasoning":{"supported":true,"effort":["low","max"]}},
		"limit":{"context":250000,"output":48000}}`)
	for _, route := range []string{OpenCodeGoRouteAnthropic, OpenCodeGoRouteChat} {
		info := OpenCodeGoCatalogModel(route, raw)
		if info.ID != "future-vision" || info.Name != "Future" || info.RecommendedRoute != OpenCodeGoRouteAnthropic ||
			info.BaseURL != OpenCodeGoBaseURL(route) || info.ContextWindow != 250000 || info.MaxOutputTokens != 48000 ||
			!info.Reasoning || !slices.Equal(info.ReasoningEfforts, []string{"low", "max"}) ||
			!slices.Equal(info.InputModalities, []ModelModality{ModalityText, ModalityImage}) {
			t.Fatalf("%s: %+v", route, info)
		}
	}
	for _, row := range [][]byte{raw, []byte(`{"id":"grok-4.7","type":"decision"}`), []byte(`{"id":"grok-4.7","type":"embedding"}`), []byte(`{"id":"future"}`)} {
		if info := OpenCodeGoCatalogModel(OpenCodeGoRouteResponses, row); info.ID != "" {
			t.Fatalf("unexpected Responses model: %+v", info)
		}
	}
	if got := OpenCodeGoCatalogModel(OpenCodeGoRouteChat, []byte(`{"id":"qwen3.7-plus","type":"chat","recommended_api":"messages"}`)); got.ID == "" || got.RecommendedRoute != OpenCodeGoRouteAnthropic {
		t.Fatalf("lost translated Chat route: %+v", got)
	}
}

func TestOpenCodeGoExactRequestBoundaries(t *testing.T) {
	for _, tc := range []struct{ kind, base, request, route string }{
		{"openai", OpenCodeGoOpenAIURL, OpenCodeGoOpenAIURL + "/chat/completions", OpenCodeGoRouteChat},
		{"anthropic", OpenCodeGoAnthropicURL, OpenCodeGoAnthropicURL + "/v1/messages", OpenCodeGoRouteAnthropic},
		{"responses", OpenCodeGoOpenAIURL, OpenCodeGoOpenAIURL + "/responses", OpenCodeGoRouteResponses},
		{"anthropic", "https://opencode.ai/zen/go", "https://opencode.ai/zen/go/v1/messages", OpenCodeGoRouteAnthropic},
		{"openai", "https://opencode.ai/inference/go/v1", "https://opencode.ai/inference/go/v1/chat/completions", OpenCodeGoRouteChat},
	} {
		for _, exact := range []string{"", tc.request} {
			if route, ok := OpenCodeGoRequestRoute(tc.kind, tc.base, exact); !ok || route != tc.route {
				t.Errorf("route %v %q: %q", tc, exact, route)
			}
		}
		for _, override := range []string{"https://opencode.ai/zen/v1/messages", "https://opencode.ai/inference/openai/v1/responses", tc.request + "?a=1", tc.request + "#frag", "https://opencode.ai.example/inference/go/v1/messages"} {
			if _, ok := OpenCodeGoRequestRoute(tc.kind, tc.base, override); ok {
				t.Errorf("recognized %q", override)
			}
		}
	}
}
