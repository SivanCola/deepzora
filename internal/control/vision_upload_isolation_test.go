package control

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/provider/openai"
)

func TestOfficialVisionUploadUsesInstanceRouteWithoutGlobalConfigEnv(t *testing.T) {
	globalHome := filepath.Join(t.TempDir(), "global-home")
	if err := os.MkdirAll(globalHome, 0o700); err != nil {
		t.Fatal(err)
	}
	globalConfig := "default_model = \"global-sentinel\"\n[[providers]]\nname = \"global-sentinel\"\nkind = \"openai\"\nbase_url = \"http://127.0.0.1:9/v1\"\nmodels = [\"x\"]\napi_key_env = \"DEEPZORA_CONNECTION_WP04VISION_KEY\"\n"
	if err := os.WriteFile(filepath.Join(globalHome, "config.toml"), []byte(globalConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalHome, ".env"), []byte("DEEPZORA_CONNECTION_WP04VISION_KEY=vision-sentinel\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEEPZORA_HOME", globalHome)
	if _, exists := os.LookupEnv("DEEPZORA_CONNECTION_WP04VISION_KEY"); exists {
		t.Fatal("sentinel credential unexpectedly exists before the test")
	}
	envBefore := append([]string(nil), os.Environ()...)

	entry := config.ProviderEntry{
		Name: "deepseek", Kind: "openai", BaseURL: "https://api.deepseek.com/v1", Models: []string{"vision"},
	}
	entry = entry.WithAPIKeyForProbe("ds-key")
	cfg := config.Default()
	cfg.DefaultModel = "deepseek/vision"
	cfg.Providers = []config.ProviderEntry{entry}
	c := newOwnedTestController(t, Options{WorkspaceRoot: t.TempDir(), ModelRef: "deepseek/vision", ImageRouteConfig: cfg})

	oldUpload := uploadVisionFile
	t.Cleanup(func() { uploadVisionFile = oldUpload })
	var got provider.FileUpload
	uploadVisionFile = func(_ context.Context, req provider.FileUpload) (string, error) {
		got = req
		return "file-isolated", nil
	}
	id, err := c.uploadOfficialVisionFile("large.png", []byte("image-bytes"))
	if err != nil || id != "file-isolated" {
		t.Fatalf("uploadOfficialVisionFile = %q, %v", id, err)
	}
	if got.BaseURL != "https://api.deepseek.com/v1" || got.APIKey != "ds-key" || got.Protocol != "openai" || !openai.IsDeepSeek(got.BaseURL) {
		t.Fatalf("upload route = %+v", got)
	}
	if !reflect.DeepEqual(os.Environ(), envBefore) {
		t.Fatal("official vision upload mutated the process environment")
	}
	if value, ok := os.LookupEnv("DEEPZORA_CONNECTION_WP04VISION_KEY"); ok {
		t.Fatalf("global .env credential leaked into process environment: %q", value)
	}
}
