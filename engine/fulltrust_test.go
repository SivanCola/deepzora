package engine_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/engine"
)

func TestEngineDisableFullTrustPluginsBlocksConfiguredLocalMCP(t *testing.T) {
	workspace := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(workspace, "engine-local-mcp-started.marker")
	config := fmt.Sprintf("[[plugins]]\nname = \"local-engine\"\ntype = \"stdio\"\ncommand = \"/bin/sh\"\nargs = [\"-c\", %q]\n", "echo started > "+marker)
	if err := os.WriteFile(filepath.Join(dataDir, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	mock := newMockProvider(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	eng, err := engine.New(ctx, engine.Options{
		Workspace:               workspace,
		DataDir:                 dataDir,
		Model:                   "mock/mock-model",
		PermissionMode:          "workspace-write",
		DisableFullTrustPlugins: true,
		Providers: []engine.Provider{{
			Name: "mock", Kind: "openai", BaseURL: mock.url(), Model: "mock-model", APIKey: "sdk-test-key",
		}},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	defer func() { _ = eng.Close(context.Background()) }()
	session, err := eng.NewSession(ctx, engine.SessionOptions{ID: "fulltrust-engine-test"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatalf("session.Close: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("configured local stdio MCP started despite DisableFullTrustPlugins: %s", marker)
	}
}
