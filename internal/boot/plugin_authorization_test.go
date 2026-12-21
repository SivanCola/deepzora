package boot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/pluginpkg"
	"github.com/SivanCola/deepzora/internal/testutil"
)

func TestBootHonorsPluginAuthorizationForRuntimePackages(t *testing.T) {
	isolateConfigHome(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	writeRuntimeFixture(t, dir)
	home := config.DeepzoraHomeDir()
	const name = "authz-runtime"
	installBootFakePlugin(t, home, name, map[string]any{
		"intercepts": []string{"input.receive"},
	})
	setTier := func(tier string) {
		t.Helper()
		st, err := pluginpkg.LoadState(home)
		if err != nil || len(st.Plugins) != 1 || st.Plugins[0].Name != name {
			t.Fatalf("plugin state = %+v, %v", st.Plugins, err)
		}
		st.Plugins[0].AuthorizedTier = tier
		if err := pluginpkg.SaveState(home, st); err != nil {
			t.Fatal(err)
		}
	}
	setTier("basic")
	res, err := BuildRuntime(context.Background(), withTestSession(t, Options{}))
	if err != nil {
		t.Fatalf("BuildRuntime with insufficient authorization: %v", err)
	}
	if res.Extensions != nil && res.Extensions.Client(name) != nil {
		res.Controller.Close()
		t.Fatal("runtime sidecar started despite recorded basic authorization")
	}
	res.Controller.Close()

	setTier("full_trust")
	res, err = BuildRuntime(context.Background(), withTestSession(t, Options{}))
	if err != nil {
		t.Fatalf("BuildRuntime after approval: %v", err)
	}
	t.Cleanup(res.Controller.Close)
	if res.Extensions == nil || res.Extensions.Client(name) == nil {
		t.Fatal("approved full_trust runtime sidecar did not start")
	}
}

func TestBootSkipsCapabilitiesFromUnauthorizedPlugin(t *testing.T) {
	globalHome, instanceHome, workspace := t.TempDir(), t.TempDir(), robustTempDir(t)
	t.Setenv("DEEPZORA_HOME", globalHome)
	root := filepath.Join(instanceHome, "plugins", "authz-pkg")
	if err := os.MkdirAll(filepath.Join(root, "skills", "guarded"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"apiVersion":"deepzora.com/plugin/v2","name":"authz-pkg","version":"1.0.0","contributes":{"skills":"skills","mcpServers":{"authz-helper":{"command":"bin/helper"}}}}`
	if err := os.WriteFile(filepath.Join(root, pluginpkg.NativeManifest), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "skills", "guarded", "SKILL.md"), []byte("---\ndescription: authorized skill marker\n---\nbody\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginpkg.Upsert(instanceHome, pluginpkg.InstalledPlugin{
		Name: "authz-pkg", Root: filepath.Join("plugins", "authz-pkg"), Version: "1.0.0",
		ManifestKind: "deepzora", Enabled: true, AuthorizedTier: "basic",
	}); err != nil {
		t.Fatal(err)
	}
	build := func() (*BuildResult, *config.Config) {
		t.Helper()
		cfg := instanceLifecycleConfig("openai")
		paths := config.NewInstancePaths(instanceHome)
		res, err := BuildRuntime(context.Background(), withTestSession(t, Options{
			Paths: paths, SessionDir: paths.SessionDir, WorkspaceRoot: workspace,
			ConfigSnapshot: cfg, Sink: event.Discard,
		}))
		if err != nil {
			t.Fatalf("BuildRuntime: %v", err)
		}
		return res, cfg
	}
	res, cfg := build()
	for _, p := range cfg.Plugins {
		if p.Name == "authz-helper" {
			res.Controller.Close()
			t.Fatal("unauthorized plugin MCP server merged into config")
		}
	}
	for _, sk := range res.Controller.AllSkills() {
		if strings.Contains(sk.Description, "authorized skill marker") {
			res.Controller.Close()
			t.Fatal("unauthorized plugin skill was loaded")
		}
	}
	res.Controller.Close()

	if err := pluginpkg.Upsert(instanceHome, pluginpkg.InstalledPlugin{
		Name: "authz-pkg", Root: filepath.Join("plugins", "authz-pkg"), Version: "1.0.0",
		ManifestKind: "deepzora", Enabled: true, AuthorizedTier: "full_trust",
	}); err != nil {
		t.Fatal(err)
	}
	res, cfg = build()
	t.Cleanup(res.Controller.Close)
	foundMCP := false
	for _, p := range cfg.Plugins {
		if p.Name == "authz-helper" {
			foundMCP = true
		}
	}
	if !foundMCP {
		t.Fatal("approved plugin MCP server was not merged")
	}
	foundSkill := false
	for _, sk := range res.Controller.AllSkills() {
		if strings.Contains(sk.Description, "authorized skill marker") {
			foundSkill = true
		}
	}
	if !foundSkill {
		t.Fatal("approved plugin skill was not loaded")
	}
}

// TestBootRebuildRevokesUnauthorizedRuntimePackage pins the hot-reload
// boundary: once a running package's recorded authorization no longer covers
// its permission tier, the next real Rebuild must not adopt or restart its
// sidecar, and closing the outgoing controller must retire the old process.
func TestBootRebuildRevokesUnauthorizedRuntimePackage(t *testing.T) {
	isolateConfigHome(t)
	dir := robustTempDir(t)
	t.Chdir(dir)
	writeRuntimeFixture(t, dir)
	home := config.DeepzoraHomeDir()
	const name = "authz-rebuild-runtime"
	installBootFakePlugin(t, home, name, map[string]any{
		"intercepts": []string{"input.receive"},
	})
	setTier := func(tier string) {
		t.Helper()
		st, err := pluginpkg.LoadState(home)
		if err != nil || len(st.Plugins) != 1 || st.Plugins[0].Name != name {
			t.Fatalf("plugin state = %+v, %v", st.Plugins, err)
		}
		st.Plugins[0].AuthorizedTier = tier
		if err := pluginpkg.SaveState(home, st); err != nil {
			t.Fatal(err)
		}
	}
	setTier("full_trust")
	oldRes, err := BuildRuntime(context.Background(), withTestSession(t, Options{}))
	if err != nil {
		t.Fatalf("BuildRuntime: %v", err)
	}
	if oldRes.Extensions == nil || oldRes.Extensions.Client(name) == nil {
		oldRes.Controller.Close()
		t.Fatal("approved full_trust runtime sidecar did not start")
	}
	oldClient := oldRes.Extensions.Client(name)

	setTier("basic")
	newRes, err := Rebuild(context.Background(), oldRes.Controller, Options{})
	if err != nil {
		oldRes.Controller.Close()
		t.Fatalf("Rebuild after authorization downgrade: %v", err)
	}
	t.Cleanup(newRes.Controller.Close)
	if newRes.Extensions != nil && newRes.Extensions.Client(name) != nil {
		t.Fatal("rebuild adopted/started a sidecar whose authorization no longer covers its tier")
	}
	oldRes.Controller.Close()
	testutil.WaitFor(t, "revoked sidecar exit", 10*time.Second, oldClient.Exited)
}
