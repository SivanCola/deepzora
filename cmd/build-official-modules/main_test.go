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
	if len(descriptors) != 2 {
		t.Fatalf("built %d descriptors, want 2", len(descriptors))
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
	if len(offlineDescriptors) != 2 {
		t.Fatalf("offline list = %d descriptors, want 2", len(offlineDescriptors))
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
	if len(discovered) != 2 {
		t.Fatalf("HTTP discover = %d descriptors, want 2", len(discovered))
	}
	plan, err := center.Plan(context.Background(), repo, plugincenter.InstallRequest{ID: "official/scheduler"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := center.Apply(context.Background(), repo, plugincenter.InstallRequest{ID: "official/scheduler", PlanID: plan.PlanID}); err != nil {
		t.Fatal(err)
	}
	state, err := center.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if len(state) != 1 || state[0].Descriptor.ID != "official/scheduler" || !state[0].Enabled {
		t.Fatalf("HTTP installed state = %+v", state)
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "scheduler", "skills", "scheduler-guide", "SKILL.md")); err != nil {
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
	if !fresh.CodingEnabled() || fresh.SchedulerEnabled() {
		t.Fatalf("fresh modules = %+v", fresh.States())
	}

	install("official/scheduler")
	install("official/coding")
	selection := modules.ResolveAt(home, state, nil)
	for _, id := range modules.All {
		if !selection.Enabled(id) {
			t.Fatalf("module %s not enabled after install: %+v", id, selection.States())
		}
	}
	if selection.State(modules.Scheduler).Source != "plugincenter:official/scheduler" {
		t.Fatalf("scheduler source = %+v", selection.State(modules.Scheduler))
	}
	schedulerSkill := filepath.Join(home, "plugins", "scheduler", "skills", "scheduler-guide", "SKILL.md")
	if _, err := os.Stat(schedulerSkill); err != nil {
		t.Fatalf("installed module resource missing: %v", err)
	}

	if err := center.SetEnabled(ctx, "official/scheduler", false); err != nil {
		t.Fatal(err)
	}
	if modules.ResolveAt(home, state, nil).SchedulerEnabled() {
		t.Fatal("disabled scheduler module remained enabled")
	}
	if err := center.SetEnabled(ctx, "official/scheduler", true); err != nil {
		t.Fatal(err)
	}
	if !modules.ResolveAt(home, state, nil).SchedulerEnabled() {
		t.Fatal("re-enabled scheduler module did not become active")
	}

	if _, err := center.Uninstall(ctx, plugincenter.UninstallRequest{ID: "official/scheduler"}); err != nil {
		t.Fatal(err)
	}
	selection = modules.ResolveAt(home, state, nil)
	if selection.SchedulerEnabled() {
		t.Fatal("uninstalled scheduler module remained enabled")
	}
	if !selection.CodingEnabled() {
		t.Fatalf("coding changed after scheduler uninstall: %+v", selection.States())
	}
}
