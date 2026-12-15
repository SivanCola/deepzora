package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNewProviderReceiptAndExplicitVerification(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	app.ctx = t.Context()
	t.Cleanup(app.closeSessionServices)
	t.Setenv("DEEPSEEK_API_KEY", "unrelated-template-key")
	key := "new-independent-test-key"
	var probes atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("probe used the wrong credential")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["tools"] != nil || body["model"] != "deepseek-v4-pro" {
			t.Errorf("probe model = %v or tools present", body["model"])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer endpoint.Close()
	before := app.Settings()
	change := ModelSettingsChange{
		Kind: "connection_add", RequestID: "setup", ExpectedFingerprint: before.ModelSettingsFingerprint,
		PresetID: "deepseek-chat", Protocol: "openai", BaseURL: endpoint.URL + "/v1", Key: &key,
		InitialModel: "deepseek-v4-pro",
	}
	result := app.ApplyModelSettings(change)
	if !result.Persisted || len(result.AddedConnections) != 1 || probes.Load() != 0 {
		t.Fatalf("save should identify one new connection without probing: %+v", result)
	}
	receipt := app.GetModelSettingsRequest("setup")
	if !slices.Equal(receipt.AddedConnections, result.AddedConnections) {
		t.Fatal("retry lookup lost the created connection identity")
	}
	raw, err := json.Marshal(receipt)
	if err != nil || strings.Contains(string(raw), key) {
		t.Fatal("unsafe or unreadable receipt")
	}
	view := app.Settings()
	if view.ModelSettingsFingerprint != result.Revision {
		t.Fatal("save receipt and current settings disagree")
	}
	if view.DefaultModel != before.DefaultModel {
		t.Fatal("creating the connection changed the global default before starting a conversation")
	}
	for _, p := range view.Providers {
		if p.Name != result.AddedConnections[0] {
			continue
		}
		if !p.KeySet || p.Name == "deepseek-flash" || p.APIKeyEnv == "DEEPSEEK_API_KEY" || !slices.Contains(p.Models, "deepseek-v4-pro") {
			t.Fatalf("new connection has key=%v independent=%v models=%v", p.KeySet, p.APIKeyEnv != "DEEPSEEK_API_KEY", p.Models)
		}
		if p.Default != "deepseek-v4-pro" {
			t.Fatalf("saved connection default=%q, want deepseek-v4-pro", p.Default)
		}
		if err := app.TestProviderModel(p, "deepseek-v4-pro", ""); err != nil {
			t.Fatalf("probe newly saved provider: %v", err)
		}
	}
	if probes.Load() != 1 || len(app.tabs) != 0 {
		t.Fatalf("got %d probes, %d unexpected tabs", probes.Load(), len(app.tabs))
	}
	selected := result.AddedConnections[0] + "/deepseek-v4-pro"
	preference := app.ApplyModelSettings(ModelSettingsChange{
		Kind: "preference", Field: "default", Ref: selected,
		RequestID: "use-verified", ExpectedFingerprint: result.Revision,
	})
	if !preference.Persisted {
		t.Fatalf("select verified model: %+v", preference.Issues)
	}
	if model, _ := desktopNewSessionDefaults("global", ""); model != selected {
		t.Fatalf("new session model=%q, want %q", model, selected)
	}
}

func TestNewConnectionRejectsUnknownInitialModel(t *testing.T) {
	isolateDesktopUserDirs(t)
	app := NewApp()
	app.ctx = t.Context()
	t.Cleanup(app.closeSessionServices)
	before := app.Settings()
	key := "unused-fixture"
	result := app.ApplyModelSettings(ModelSettingsChange{
		Kind: "connection_add", RequestID: "unsupported", ExpectedFingerprint: before.ModelSettingsFingerprint,
		PresetID: "deepseek-chat", Key: &key, InitialModel: "outside-this-connection",
	})
	if result.Persisted || len(result.AddedConnections) != 0 || len(result.Issues) == 0 {
		t.Fatal("a model outside the new connection must be rejected before saving")
	}
	if after := app.Settings(); after.ModelSettingsFingerprint != before.ModelSettingsFingerprint || len(after.Providers) != len(before.Providers) {
		t.Fatal("rejected connection changed the stored configuration")
	}
}
