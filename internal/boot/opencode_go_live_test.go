//go:build live

package boot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/netclient"
	"github.com/SivanCola/deepzora/internal/provider"
)

// The live catalog can gain new models between Pi releases. Verify current
// recommended routes and report any omissions without logging credentials.
func TestLiveOpenCodeGoCatalog(t *testing.T) {
	key := os.Getenv("OPENCODE_GO_API_KEY")
	if key == "" {
		t.Skip("OPENCODE_GO_API_KEY is required")
	}
	preset, _ := config.CuratedProviderPreset("opencode-go-recommended")
	seen := map[string]bool{}
	for _, entry := range preset.Entries {
		entry = entry.WithAPIKeyForProbe(key)
		models, err := entry.FetchModelCatalogWithProxy(context.Background(), netclient.ProxySpec{Mode: netclient.ModeAuto})
		if err != nil {
			t.Fatal(strings.ReplaceAll(err.Error(), key, "[redacted]"))
		}
		route, _ := provider.OfficialOpenCodeGoRoute(entry.Kind, entry.BaseURL)
		for _, m := range models {
			if route != m.RecommendedRoute {
				continue
			}
			seen[m.ID] = true
			if !entry.HasModel(m.ID) {
				t.Logf("new online model %s/%s", route, m.ID)
				continue
			}
			lim, ok := provider.LookupOfficialOpenCodeGo(entry.Kind, entry.BaseURL, m.ID)
			if !ok || lim.Context != m.ContextWindow || lim.MaxOutput != m.MaxOutputTokens ||
				entry.HasVisionModel(m.ID) != m.SupportsInput(provider.ModalityImage) {
				t.Errorf("model metadata changed for %s/%s", route, m.ID)
			}
		}
		for _, id := range entry.ModelList() {
			if !seen[id] {
				t.Errorf("missing recommended route %s/%s", route, id)
			}
		}
		t.Logf("%s: %d routes including compatible alternatives", route, len(models))
	}
	t.Logf("distinct recommended models=%d", len(seen))
}

// Opt-in release acceptance: 12 logical requests, at most 512 output tokens
// per request. No user history is sent. The credential exists only in the
// process environment and neither prompts nor reasoning are logged.
func TestLiveOpenCodeGoV10Acceptance(t *testing.T) {
	key := os.Getenv("OPENCODE_GO_API_KEY")
	if key == "" {
		t.Skip("OPENCODE_GO_API_KEY is required")
	}
	requests, attempts, input, output := 0, 0, 0, 0
	var reasoningSeen bool
	t.Cleanup(func() {
		t.Logf("logical requests=%d actual HTTP attempts=%d input_tokens=%d output_tokens=%d", requests, attempts, input, output)
	})
	newModel := func(t *testing.T, kind, model, effort string) provider.Provider {
		t.Helper()
		base := provider.OpenCodeGoOpenAIURL
		if kind == "anthropic" {
			base = provider.OpenCodeGoAnthropicURL
		}
		if strings.HasSuffix(t.Name(), "/legacy") {
			base = "https://opencode.ai/zen/go/v1"
		}
		entry := config.ProviderEntry{Name: "opencode-v10-acceptance", Kind: kind, BaseURL: base,
			Model: model, APIKeyEnv: "OPENCODE_GO_API_KEY", Effort: effort,
			Thinking: "enabled", MaxOutputTokens: 512, ResponsesMode: "stateless"}
		if !provider.OpenCodeGoDeepSeekModel(model) {
			entry.Thinking = "adaptive"
		}
		entry.ResolveAPIKeyFromProcessEnvForProbe()
		p, err := NewProviderWithProxy(&entry, netclient.ProxySpec{Mode: netclient.ModeAuto})
		if err != nil {
			t.Fatal(strings.ReplaceAll(err.Error(), key, "[redacted]"))
		}
		t.Cleanup(func() {
			if closer, ok := p.(interface{ CloseIdleConnections() }); ok {
				closer.CloseIdleConnections()
			}
		})
		return p
	}
	collect := func(t *testing.T, p provider.Provider, req provider.Request) provider.Message {
		t.Helper()
		requests++
		ctx, cancel := context.WithTimeout(provider.WithIndependentRequestAttemptCounter(provider.WithCacheSession(context.Background(), "opencode-v10-release-acceptance")), 90*time.Second)
		defer cancel()
		defer func() {
			if u := provider.UsageWithRequestAttemptCount(ctx, nil); u != nil {
				attempts += u.RequestCount
			}
		}()
		ch, err := p.Stream(ctx, req)
		if err != nil {
			t.Fatal(strings.ReplaceAll(err.Error(), key, "[redacted]"))
		}
		message := provider.Message{Role: provider.RoleAssistant}
		var usage provider.Usage
		for chunk := range ch {
			switch chunk.Type {
			case provider.ChunkText:
				message.Content += chunk.Text
			case provider.ChunkReasoning:
				message.ReasoningContent += chunk.Text
			case provider.ChunkToolCall:
				if chunk.ToolCall != nil {
					message.ToolCalls = append(message.ToolCalls, *chunk.ToolCall)
				}
			case provider.ChunkUsage:
				if chunk.Usage != nil {
					usage = *chunk.Usage
				}
			case provider.ChunkServerSearch:
				if chunk.ServerSearch != nil {
					message.ServerSearch = append(message.ServerSearch, *chunk.ServerSearch)
				}
			case provider.ChunkResponsesItem:
				message.ResponsesItems = append(message.ResponsesItems, chunk.ResponsesItem)
			case provider.ChunkError:
				if chunk.Err != nil {
					t.Error(strings.ReplaceAll(chunk.Err.Error(), key, "[redacted]"))
				}
			}
		}
		reasoningSeen = reasoningSeen || message.ReasoningContent != ""
		input += usage.PromptTokens
		output += usage.CompletionTokens
		t.Logf("request=%d prompt=%d completion=%d cache_hits=%d text_bytes=%d reasoning_bytes=%d tool_calls=%d", requests, usage.PromptTokens, usage.CompletionTokens, usage.CacheHitTokens, len(message.Content), len(message.ReasoningContent), len(message.ToolCalls))
		if len(message.Content) == 0 && len(message.ToolCalls) == 0 {
			t.Fatal("no visible answer or tool call")
		}
		return message
	}
	for _, test := range []struct{ kind, model string }{
		{"openai", "deepseek-v4.1-flash"}, {"openai", "deepseek-v4-pro"}, {"openai", "glm-5.3"},
		{"anthropic", "minimax-m3"}, {"responses", "grok-4.7"},
	} {
		t.Run(test.kind+"/"+test.model, func(t *testing.T) {
			effort := "high"
			if provider.OpenCodeGoDeepSeekModel(test.model) {
				effort = "max"
			}
			p := newModel(t, test.kind, test.model, effort)
			collect(t, p, provider.Request{Messages: []provider.Message{{Role: provider.RoleSystem, Content: "You are Deepzora, a coding assistant running a small protocol integration test."}, {Role: provider.RoleUser, Content: "Reply with just OK."}}, MaxTokens: 128})
		})
	}
	t.Run("legacy", func(t *testing.T) {
		p := newModel(t, "openai", "qwen3.7-plus", "")
		collect(t, p, provider.Request{Messages: []provider.Message{{Role: provider.RoleUser, Content: "Reply with just OK."}}, MaxTokens: 256})
	})
	t.Run("tool-replay", func(t *testing.T) {
		p := newModel(t, "openai", "deepseek-v4.1-flash", "max")
		tools := []provider.ToolSchema{{Name: "get_marker", Description: "Return the integration-test marker. Call this tool before answering.", Parameters: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)}}
		messages := []provider.Message{{Role: provider.RoleSystem, Content: "You are Deepzora, a coding assistant. Call get_marker once, then report its result."}, {Role: provider.RoleUser, Content: "Call get_marker now."}}
		first := collect(t, p, provider.Request{Messages: messages, Tools: tools, MaxTokens: 512})
		if len(first.ToolCalls) != 1 || first.ToolCalls[0].Name != "get_marker" || first.ToolCalls[0].ID == "" {
			t.Fatal("expected one identified get_marker call")
		}
		// Go can stream a valid function call without any reasoning deltas.
		// Exercise the same empty-string replay policy as the agent.
		if first.ReasoningContent == "" && !provider.AllowsEmptyReasoningFallback(p) {
			t.Fatal("missing required reasoning for tool replay")
		}
		messages = append(messages, first)
		for _, call := range first.ToolCalls {
			messages = append(messages, provider.Message{Role: provider.RoleTool, ToolCallID: call.ID, Name: call.Name, Content: "protocol-round-trip-ok"})
		}
		second := collect(t, p, provider.Request{Messages: messages, Tools: tools, MaxTokens: 256})
		if !strings.Contains(second.Content, "protocol-round-trip-ok") {
			t.Fatal("tool result was not retained")
		}
		messages = append(messages, second, provider.Message{Role: provider.RoleUser, Content: "Repeat only the marker from the previous tool result."})
		third := collect(t, p, provider.Request{Messages: messages, Tools: tools, MaxTokens: 128})
		if !strings.Contains(third.Content, "protocol-round-trip-ok") {
			t.Fatal("multi-turn history lost the tool result")
		}
	})
	t.Run("vision", func(t *testing.T) {
		p := newModel(t, "openai", "deepseek-v4.1-flash", "high")
		img := image.NewRGBA(image.Rect(0, 0, 32, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
		answer := collect(t, p, provider.Request{Messages: []provider.Message{{Role: provider.RoleUser, Content: "What is the main color of this image? Reply with one English color word.", Images: []string{dataURL}}}, MaxTokens: 128})
		if !strings.Contains(strings.ToLower(answer.Content), "red") {
			t.Fatal("image content was not recognized")
		}
	})
	for _, kind := range []string{"anthropic", "responses"} {
		t.Run("translated/"+kind, func(t *testing.T) {
			p := newModel(t, kind, "deepseek-v4.1-flash", "low")
			collect(t, p, provider.Request{Messages: []provider.Message{{Role: provider.RoleUser, Content: "Reply with just OK."}}, MaxTokens: 512})
		})
	}
	if requests == 12 && !reasoningSeen {
		t.Fatal("no streamed reasoning observed across the acceptance run")
	}
}
