package service

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestProviderEndpointValidatedBeforeCatalogDiscovery(t *testing.T) {
	isolateDesktopUserDirs(t)
	var calls atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer gateway.Close()
	app := &App{}
	address := gateway.URL + "/v1#unsupported"
	if _, err := app.AddProviderConnectionWithURL("magpie", "", "fixture", address); err == nil {
		t.Fatal("connection with fragment was accepted")
	}
	if _, err := app.AddProviderConnectionWithOptions("magpie", "", "fixture", address, "openai"); err == nil {
		t.Fatal("connection with options accepted a fragment")
	}
	if _, err := app.discoverMagpieConnection("magpie", "", "fixture", address, "openai"); err == nil {
		t.Fatal("model settings discovery accepted a fragment")
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("invalid endpoints reached discovery %d times", got)
	}
	if _, err := app.AddProviderConnectionWithURL("magpie", "", "fixture", "  "); err == nil {
		t.Fatal("explicit URL must be non-empty")
	}
}

func TestConnectionValidationMatchesConfigCommit(t *testing.T) {
	isolateDesktopUserDirs(t)
	for _, raw := range []string{"http://:1234", "https://user:pw@example.test", "file:///tmp/key", "https://example.test/v1#frag"} {
		cfg := &config.Config{}
		err := addProviderConnectionConfig(cfg, ModelSettingsChange{PresetID: "magpie", BaseURL: raw})
		if err == nil || err.Error() != "invalid provider base URL" || len(cfg.Providers) != 0 {
			t.Fatal("invalid override touched configuration or returned an inconsistent error")
		}
	}
}
