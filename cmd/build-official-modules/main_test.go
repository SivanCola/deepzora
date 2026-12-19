package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"aead.dev/minisign"
	"github.com/SivanCola/deepzora/internal/modules"
	"github.com/SivanCola/deepzora/internal/plugincenter"
)

func buildTestRepository(t *testing.T) (string, minisign.PublicKey) {
	t.Helper()
	pub, priv, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join("..", "..", "official", "modules")
	entries, err := os.ReadDir(source)
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(source, entry.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "module.json"))
		if err != nil {
			continue
		}
		var spec moduleSpec
		if err := json.Unmarshal(raw, &spec); err != nil {
			t.Fatal(err)
		}
		bundle, err := buildBundle(dir, spec)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(bundle)
		bundleName := spec.Name + "-" + spec.Version + "-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
		if err := os.WriteFile(filepath.Join(repo, bundleName), bundle, 0o644); err != nil {
			t.Fatal(err)
		}
		desc := plugincenter.Descriptor{
			SchemaVersion: plugincenter.DescriptorSchemaVersion,
			ID:            spec.ID, Name: spec.Name, Version: spec.Version, Description: spec.Description,
			Platform: runtime.GOOS, Arch: runtime.GOARCH, EngineVersion: spec.EngineVersion,
			HostProtocol: plugincenter.DefaultHostProtocol,
			Digest:       "sha256:" + hex.EncodeToString(sum[:]),
			BundleURL:    bundleName, Dependencies: spec.Dependencies,
		}
		if err := plugincenter.SignDescriptor(priv, &desc); err != nil {
			t.Fatal(err)
		}
		descBytes, err := json.MarshalIndent(desc, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, spec.Name+".artifact.json"), append(descBytes, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo, pub
}

func TestOfficialRepositoryIndexServesHTTPDiscoveryAndInstall(t *testing.T) {
	pub, priv, err := minisign.GenerateEdDSAKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	repoDir := t.TempDir()
	descriptors, err := buildOfficialModules(filepath.Join("..", "..", "official", "modules"), repoDir, runtime.GOOS, runtime.GOARCH, priv)
	if err != nil {
		t.Fatal(err)
	}
	if len(descriptors) != 5 {
		t.Fatalf("built %d descriptors, want 5", len(descriptors))
	}
	indexPath := filepath.Join(repoDir, "official-index.json")
	if err := writeOfficialIndex(indexPath, descriptors); err != nil {
		t.Fatal(err)
	}

	// The offline repository still lists only the five artifact descriptors.
	offline, err := plugincenter.OpenOfflineRepository(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	offlineDescriptors, err := plugincenter.ListDescriptors(context.Background(), offline)
	if err != nil {
		t.Fatal(err)
	}
	if len(offlineDescriptors) != 5 {
		t.Fatalf("offline list = %d descriptors, want 5", len(offlineDescriptors))
	}

	server := httptest.NewServer(http.FileServer(http.Dir(repoDir)))
	t.Cleanup(server.Close)
	repo, err := plugincenter.OpenRepository(server.URL + "/official-index.json")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	center, err := plugincenter.New(plugincenter.Options{
		Home: home, Keys: []minisign.PublicKey{pub},
		Host: plugincenter.HostEnvironment{Platform: runtime.GOOS, Arch: runtime.GOARCH, HostProtocol: plugincenter.DefaultHostProtocol, EngineVersion: "0.1.0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	discovered, err := center.Discover(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(discovered) != 5 {
		t.Fatalf("HTTP discover = %d descriptors, want 5", len(discovered))
	}
	plan, err := center.Plan(context.Background(), repo, plugincenter.InstallRequest{ID: "official/browser"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := center.Apply(context.Background(), repo, plugincenter.InstallRequest{ID: "official/browser", PlanID: plan.PlanID}); err != nil {
		t.Fatal(err)
	}
	state, err := center.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if len(state) != 1 || state[0].Descriptor.ID != "official/browser" || !state[0].Enabled {
		t.Fatalf("HTTP installed state = %+v", state)
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "browser", "skills", "browser-guide", "SKILL.md")); err != nil {
		t.Fatalf("HTTP installed module resource missing: %v", err)
	}
}

func TestOfficialModuleArtifactsInstallAndToggleModules(t *testing.T) {
	repoDir, pub := buildTestRepository(t)
	repo, err := plugincenter.OpenOfflineRepository(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	center, err := plugincenter.New(plugincenter.Options{
		Home: home, Keys: []minisign.PublicKey{pub},
		Host: plugincenter.HostEnvironment{Platform: runtime.GOOS, Arch: runtime.GOARCH, HostProtocol: plugincenter.DefaultHostProtocol, EngineVersion: "0.1.0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	install := func(id string) plugincenter.Plan {
		t.Helper()
		plan, err := center.Plan(ctx, repo, plugincenter.InstallRequest{ID: id})
		if err != nil {
			t.Fatalf("plan %s: %v", id, err)
		}
		if _, err := center.Apply(ctx, repo, plugincenter.InstallRequest{ID: id, PlanID: plan.PlanID}); err != nil {
			t.Fatalf("install %s: %v", id, err)
		}
		return plan
	}

	// Fresh home: only the builtin coding module is active.
	state := t.TempDir()
	fresh := modules.ResolveAt(home, state, nil)
	if !fresh.CodingEnabled() || fresh.BrowserEnabled() || fresh.TeamEnabled() || fresh.SchedulerEnabled() || fresh.BotsEnabled() {
		t.Fatalf("fresh modules = %+v", fresh.States())
	}

	// Installing bots pulls team through its signed dependency.
	botsPlan := install("official/bots")
	var installedIDs []string
	for _, action := range botsPlan.Actions {
		installedIDs = append(installedIDs, action.ID)
	}
	if len(botsPlan.Actions) != 2 {
		t.Fatalf("bots plan actions = %v, want team+bots", installedIDs)
	}
	selection := modules.ResolveAt(home, state, nil)
	if !selection.TeamEnabled() || !selection.BotsEnabled() {
		t.Fatalf("installed team/bots modules = %+v", selection.States())
	}
	if selection.State(modules.Team).Source != "plugincenter:official/team" {
		t.Fatalf("team source = %+v", selection.State(modules.Team))
	}
	teamSkill := filepath.Join(home, "plugins", "team", "skills", "team-guide", "SKILL.md")
	if _, err := os.Stat(teamSkill); err != nil {
		t.Fatalf("installed module resource missing: %v", err)
	}

	// Scheduler is independent from team and browser remains opt-in.
	install("official/scheduler")
	install("official/browser")
	install("official/coding")
	selection = modules.ResolveAt(home, state, nil)
	for _, id := range modules.All {
		if !selection.Enabled(id) {
			t.Fatalf("module %s not enabled after install: %+v", id, selection.States())
		}
	}

	// Disabling and re-enabling the official module toggles its runtime state.
	if err := center.SetEnabled(ctx, "official/browser", false); err != nil {
		t.Fatal(err)
	}
	if modules.ResolveAt(home, state, nil).BrowserEnabled() {
		t.Fatal("disabled browser module remained enabled")
	}
	if err := center.SetEnabled(ctx, "official/browser", true); err != nil {
		t.Fatal(err)
	}
	if !modules.ResolveAt(home, state, nil).BrowserEnabled() {
		t.Fatal("re-enabled browser module did not become active")
	}

	// Uninstalling browser disables its module while other modules remain.
	if _, err := center.Uninstall(ctx, plugincenter.UninstallRequest{ID: "official/browser"}); err != nil {
		t.Fatal(err)
	}
	selection = modules.ResolveAt(home, state, nil)
	if selection.BrowserEnabled() {
		t.Fatal("uninstalled browser module remained enabled")
	}
	if !selection.SchedulerEnabled() || !selection.TeamEnabled() || !selection.BotsEnabled() {
		t.Fatalf("unrelated modules changed after browser uninstall: %+v", selection.States())
	}

	// Removing team without cascade is refused while bots depends on it.
	if _, err := center.Uninstall(ctx, plugincenter.UninstallRequest{ID: "official/team"}); err == nil {
		t.Fatal("team uninstall ignored installed bots dependent")
	}
}
