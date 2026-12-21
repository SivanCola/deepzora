package config

import (
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/provider"
)

func TestOpenCodeGoVisionCatalogUsesTheEffectiveRequestURL(t *testing.T) {
	r := NewTransientModelCapabilityResolver()
	for _, kind := range []string{"openai", "anthropic", "responses"} {
		endpoint := map[string]string{"openai": "chat/completions", "anthropic": "messages", "responses": "responses"}[kind]
		e := ProviderEntry{Name: "opencode-go", Kind: kind, Model: "deepseek-v4-flash-vision-exp", BaseURL: "https://custom.example", RequestURL: "https://opencode.ai/zen/go/v1/" + endpoint}
		if got := r.Resolve(&e); got.State != CapabilitySupported {
			t.Fatalf("%s official full URL: %+v", kind, got)
		}
		e.BaseURL = "https://opencode.ai/zen/go/v1"
		e.RequestURL = "https://custom.example/v1/" + endpoint
		if got := r.Resolve(&e); got.State != CapabilityUnknown {
			t.Fatalf("%s custom endpoint inherited official vision: %+v", kind, got)
		}
	}
}

func TestOpenCodeGoRecommendedCatalogCoversPiOnce(t *testing.T) {
	preset, _ := CuratedProviderPreset("opencode-go-recommended")
	seen := map[string]bool{}
	for _, e := range preset.Entries {
		route, ok := provider.OpenCodeGoRequestRoute(e.Kind, e.BaseURL, e.RequestURL)
		if !ok || !e.HasModel(e.Default) {
			t.Fatalf("invalid %s preset", e.Name)
		}
		for _, id := range e.ModelList() {
			preferred, ok := provider.OpenCodeGoRecommendedRoute(id)
			if seen[id] || !ok || preferred != route || e.ModelOverrides[id].ContextWindow == 0 {
				t.Fatalf("unexpected recommended entry %s/%s", route, id)
			}
			seen[id] = true
		}
	}
	catalog := provider.PiCatalogModelInfos("opencode-go")
	if len(seen) != len(catalog) || len(seen) != 31 {
		t.Fatalf("recommended=%d Pi=%d", len(seen), len(catalog))
	}
	for _, info := range catalog {
		if !seen[info.ID] {
			t.Errorf("missing %s", info.ID)
		}
	}
}

func TestOpenCodeGoLiveCachePrecedence(t *testing.T) {
	r := NewTransientModelCapabilityResolver()
	e := ProviderEntry{Name: "opencode-go", Kind: "openai", BaseURL: "https://opencode.ai/zen/go/v1", Model: "glm-5.3"}
	model := provider.OpenCodeGoCatalogModel("chat", []byte(`{"id":"glm-5.3","type":"chat","recommended_api":"chat-completions","modalities":{"input":["text","image/png"]},"limit":{"context":321000,"output":12345},"capabilities":{"reasoning":{"supported":true,"effort":["low","medium"]}}}`))
	r.PutCatalog(e, []provider.ModelInfo{model})
	got := r.Resolve(&e)
	live := e.WithCatalogFacts(got.ModelInfo)
	if got.State != CapabilitySupported || got.ModelInfo.MaxOutputTokens != 12345 || live.ContextWindow != 321000 ||
		!containsString(EffortCapabilityForEntry(&live).Levels, "medium") || e.ContextWindow != 0 {
		t.Fatalf("live model: %+v %+v", got, live)
	}
	e.ModelOverrides = map[string]ProviderModelOverride{e.Model: {Vision: boolPointer(false)}}
	e.ContextWindow, e.SupportedEfforts = 4096, []string{"high"}
	explicit := e.WithCatalogFacts(model)
	if r.Resolve(&e).State != CapabilityUnsupported || explicit.ContextWindow != 4096 || explicit.SupportedEfforts[0] != "high" {
		t.Fatal("explicit values lost")
	}
	e.ModelOverrides = nil
	e.RequestURL = "https://opencode.ai/inference/openai/v1/chat/completions"
	if r.Resolve(&e).State != CapabilityUnknown {
		t.Fatal("subscription metadata leaked to another product")
	}
	e.RequestURL = ""
	for key, cached := range r.entries {
		cached.ExpiresAt = time.Now().Add(-time.Minute)
		r.entries[key] = cached
	}
	if offline := r.Resolve(&e); offline.State != CapabilityUnsupported || offline.ModelInfo.MaxOutputTokens != 131072 {
		t.Fatalf("expired cache did not fall back to Pi: %+v", offline)
	}
}
